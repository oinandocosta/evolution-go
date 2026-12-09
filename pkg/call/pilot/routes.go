package pilot

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"time"

	"github.com/evolution-foundation/evolution-go/docs"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

//go:embed ui/*
var ui embed.FS

type ticketResponse struct {
	Ticket string `json:"ticket"`
}

type pilotError struct {
	Error string `json:"error"`
}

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
	routes.GET("/guides/api-call.md", func(ctx *gin.Context) {
		ctx.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(docs.CallGuide))
	})
	routes.GET("/guides/discador-externo.md", func(ctx *gin.Context) {
		ctx.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(docs.ExternalDialerGuide))
	})
	routes.StaticFS("/ui", http.FS(assets))
	routes.POST("/ticket", auth, p.ticket)
	routes.GET("/socket", p.socket)
	p.registerRecordings(routes.Group("", auth), authenticatedInstance)
}

// @Summary Emitir ticket do piloto de chamadas
// @Description Use a chave da instância habilitada no piloto. O ticket é de uso único e expira em 30 segundos. Envie o ticket na primeira mensagem JSON do WebSocket em /call/pilot/socket.
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave da instância"
// @Success 200 {object} ticketResponse
// @Failure 401 {object} pilotError "Chave inválida"
// @Failure 404 {object} pilotError "Chamadas não habilitadas na instância"
// @Failure 409 {object} pilotError "Sessão de controle em uso"
// @Failure 503 {object} pilotError "Instância desconectada"
// @Router /call/pilot/ticket [post]
func (p *Pilot) ticket(ctx *gin.Context) {
	if instance := authenticatedInstance(ctx); instance != nil {
		p.respondTicket(ctx, instance)
	}
}

func authenticatedInstance(ctx *gin.Context) *instance_model.Instance {
	value, _ := ctx.Get("instance")
	instance, ok := value.(*instance_model.Instance)
	if !ok || instance == nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "Chave de instância inválida."})
		return nil
	}
	return instance
}

func (p *Pilot) respondTicket(ctx *gin.Context, instance *instance_model.Instance) {
	ticket, err := p.issueTicket(instance)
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
	ctx.JSON(http.StatusOK, ticketResponse{Ticket: ticket})
}

// @Summary Abrir WebSocket de controle e áudio do piloto
// @Description Envie o objeto JSON com ticket primeiro. Depois envie dial, answer, reject ou hangup. Quando recordingAvailable for true, use record:true em dial ou answer para gravar. Os estados incluem a fase, telefone e nome quando disponíveis, horários e duração. Use direction com a fase ringing para distinguir chamadas recebidas e de saída. O áudio usa PCM binário mono de 16 kHz, 16 bits little-endian, 960 amostras por quadro.
// @Tags Call
// @Success 101 "Switching Protocols"
// @Failure 400 "Upgrade WebSocket obrigatório"
// @Failure 403 "Origem do navegador recusada"
// @Router /call/pilot/socket [get]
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
