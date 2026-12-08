package pilot

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

//go:embed ui/*
var ui embed.FS

func (p *Pilot) RegisterRoutes(router *gin.Engine, auth gin.HandlerFunc) {
	if p == nil {
		return
	}

	routes := router.Group("/call/pilot", func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "no-store")
		ctx.Header("Referrer-Policy", "no-referrer")
		ctx.Header("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		ctx.Next()
	})
	assets, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err)
	}
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		panic(err)
	}
	routes.GET("", func(ctx *gin.Context) {
		ctx.Data(http.StatusOK, "text/html; charset=utf-8", index)
	})
	routes.StaticFS("/ui", http.FS(assets))
	routes.POST("/ticket", auth, p.ticket)
	routes.GET("/socket", p.socket)
}

func (p *Pilot) ticket(ctx *gin.Context) {
	value, _ := ctx.Get("instance")
	instance, ok := value.(*instance_model.Instance)
	if !ok || instance == nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Chave de instância inválida."})
		return
	}

	ticket, err := p.issueTicket(instance.Id)
	if err != nil {
		status := http.StatusServiceUnavailable
		switch {
		case errors.Is(err, errOtherInstance):
			status = http.StatusNotFound
		case errors.Is(err, errConsoleInUse):
			status = http.StatusConflict
		}
		ctx.JSON(status, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"ticket": ticket})
}

func (p *Pilot) socket(ctx *gin.Context) {
	upgrader := websocket.Upgrader{HandshakeTimeout: writeTimeout}
	socket, err := upgrader.Upgrade(ctx.Writer, ctx.Request, nil)
	if err != nil {
		return
	}
	defer socket.Close()

	socket.SetReadLimit(4096)
	_ = socket.SetReadDeadline(time.Now().Add(writeTimeout))
	var auth struct {
		Ticket string `json:"ticket"`
	}
	if err := socket.ReadJSON(&auth); err != nil {
		return
	}

	session, operator := p.claim(auth.Ticket)
	if operator == nil {
		_ = socket.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "Sessão do piloto indisponível."),
			time.Now().Add(writeTimeout),
		)
		return
	}
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if session.console == operator {
			session.console = nil
		}
	}()
	operator.run(socket)
}
