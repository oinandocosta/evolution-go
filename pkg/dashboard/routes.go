package dashboard

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type responseError struct {
	Error string `json:"error"`
}

func (d *Dashboard) RegisterRoutes(router *gin.Engine, admin gin.HandlerFunc) {
	routes := router.Group("/dashboard/api", func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "no-store")
		ctx.Next()
	})
	routes.GET("/overview", admin, d.getOverview)
	routes.GET("/history", admin, d.getHistory)
}

// @Summary Consultar situação atual das instâncias
// @Description Retorna o estado atual, os canais configurados por instância e a habilitação do piloto de chamadas. Requer a chave global do Manager.
// @Tags Dashboard
// @Produce json
// @Param apikey header string true "Chave global do Manager"
// @Success 200 {object} overview
// @Failure 401 {object} responseError "Chave inválida"
// @Failure 503 {object} responseError "Instâncias indisponíveis"
// @Router /dashboard/api/overview [get]
func (d *Dashboard) getOverview(ctx *gin.Context) {
	current, err := d.current()
	if err != nil {
		ctx.JSON(http.StatusServiceUnavailable, responseError{Error: "Não foi possível consultar as instâncias."})
		return
	}
	ctx.JSON(http.StatusOK, current)
}

// @Summary Consultar histórico do dashboard
// @Description Retorna amostras de conexão e chamadas finalizadas no piloto por período. Cada intervalo usa a amostra de conexão mais recente. Interprete samples igual a zero como intervalo sem coleta.
// @Tags Dashboard
// @Produce json
// @Param apikey header string true "Chave global do Manager"
// @Param range query string false "Período" Enums(24h,7d,30d) default(7d)
// @Success 200 {object} history
// @Failure 400 {object} responseError "Período inválido"
// @Failure 401 {object} responseError "Chave inválida"
// @Failure 503 {object} responseError "Histórico indisponível"
// @Router /dashboard/api/history [get]
func (d *Dashboard) getHistory(ctx *gin.Context) {
	period := ctx.DefaultQuery("range", "7d")
	if period != "24h" && period != "7d" && period != "30d" {
		ctx.JSON(http.StatusBadRequest, responseError{Error: "Escolha o período 24h, 7d ou 30d."})
		return
	}
	if d.db == nil {
		ctx.JSON(http.StatusServiceUnavailable, responseError{Error: "Histórico indisponível."})
		return
	}
	query, cancel := context.WithTimeout(ctx.Request.Context(), 10*time.Second)
	defer cancel()
	result, err := d.historical(query, period, time.Now())
	if err != nil {
		ctx.JSON(http.StatusServiceUnavailable, responseError{Error: "Não foi possível consultar o histórico."})
		return
	}
	ctx.JSON(http.StatusOK, result)
}
