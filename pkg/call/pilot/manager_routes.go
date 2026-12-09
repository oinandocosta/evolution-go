package pilot

import (
	"context"
	"errors"
	"net/http"
	"strings"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type managerInstances interface {
	CallInstance(context.Context, string) (*instance_model.Instance, error)
	EnableCallInstance(context.Context, string) (*instance_model.Instance, error)
}

type instanceCallStatus struct {
	InstanceID     string `json:"instanceId"`
	Name           string `json:"name"`
	Paired         bool   `json:"paired"`
	Enabled        bool   `json:"enabled"`
	Ready          bool   `json:"ready"`
	Busy           bool   `json:"busy"`
	RejectIncoming bool   `json:"rejectIncoming"`
}

type managerCalls struct {
	pilot     *Pilot
	instances managerInstances
}

func (p *Pilot) RegisterManagerRoutes(router *gin.Engine, auth gin.HandlerFunc, instances managerInstances) {
	if p == nil {
		return
	}
	handler := managerCalls{pilot: p, instances: instances}
	routes := router.Group("/call/pilot/instances/:instanceId", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	}, auth)
	routes.GET("", handler.status)
	routes.POST("/enable", handler.enable)
	routes.POST("/ticket", handler.ticket)
	p.registerRecordings(routes, func(c *gin.Context) *instance_model.Instance {
		return withCallInstance(c, instances.CallInstance)
	})
}

func (h managerCalls) statusOf(instance *instance_model.Instance) instanceCallStatus {
	h.pilot.mu.Lock()
	defer h.pilot.mu.Unlock()
	session := h.pilot.bindings[instance.Id]
	ready := session != nil && session.ctx.Err() == nil && session.ready()
	return instanceCallStatus{
		InstanceID: instance.Id, Name: instance.Name, Paired: ready || strings.TrimSpace(instance.Jid) != "",
		Enabled: h.pilot.Enabled(instance), Ready: ready, Busy: ready && session.console != nil,
		RejectIncoming: instance.RejectCall,
	}
}

func withCallInstance(c *gin.Context, load func(context.Context, string) (*instance_model.Instance, error)) *instance_model.Instance {
	id, err := uuid.Parse(c.Param("instanceId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, pilotError{Error: "ID de instância inválido."})
		return nil
	}
	instance, err := load(c.Request.Context(), id.String())
	switch {
	case errors.Is(err, instance_model.ErrInstanceNotFound):
		c.JSON(http.StatusNotFound, pilotError{Error: "Instância não encontrada."})
	case errors.Is(err, ErrUnpaired):
		c.JSON(http.StatusConflict, pilotError{Error: err.Error()})
	case err != nil || instance == nil:
		c.JSON(http.StatusServiceUnavailable, pilotError{Error: "Não foi possível preparar a instância. Confira a conexão no Manager."})
	default:
		return instance
	}
	return nil
}

// @Summary Consultar chamadas na instância selecionada
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave global do Manager"
// @Param instanceId path string true "ID da instância"
// @Success 200 {object} instanceCallStatus
// @Failure 400 {object} pilotError
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Failure 503 {object} pilotError
// @Router /call/pilot/instances/{instanceId} [get]
func (h managerCalls) status(c *gin.Context) {
	if instance := withCallInstance(c, h.instances.CallInstance); instance != nil {
		c.JSON(http.StatusOK, h.statusOf(instance))
	}
}

// @Summary Ativar chamadas na instância selecionada
// @Description Reaproveita a sessão WhatsApp pareada. A primeira ativação reinicia a conexão da instância para instalar o adaptador.
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave global do Manager"
// @Param instanceId path string true "ID da instância"
// @Success 202 {object} instanceCallStatus
// @Failure 400 {object} pilotError
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Failure 409 {object} pilotError
// @Failure 503 {object} pilotError
// @Router /call/pilot/instances/{instanceId}/enable [post]
func (h managerCalls) enable(c *gin.Context) {
	if instance := withCallInstance(c, h.instances.EnableCallInstance); instance != nil {
		c.JSON(http.StatusAccepted, h.statusOf(instance))
	}
}

// @Summary Emitir ticket para a instância selecionada no Manager
// @Description Use a chave global do Manager. Sistemas externos usam a chave da instância em POST /call/pilot/ticket.
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave global do Manager"
// @Param instanceId path string true "ID da instância"
// @Success 200 {object} ticketResponse
// @Failure 400 {object} pilotError
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Failure 409 {object} pilotError
// @Failure 503 {object} pilotError
// @Router /call/pilot/instances/{instanceId}/ticket [post]
func (h managerCalls) ticket(c *gin.Context) {
	if instance := withCallInstance(c, h.instances.CallInstance); instance != nil {
		h.pilot.respondTicket(c, instance)
	}
}
