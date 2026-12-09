package auth_middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNormalizeGroupParticipantArray(t *testing.T) {
	middleware := NewJIDValidationMiddleware()
	router := gin.New()
	router.POST("/group/participant", middleware.ValidateJIDFields("number"), middleware.ValidateMultipleNumbers("participants"),
		func(c *gin.Context) {
			var body struct {
				Participants []string `json:"participants"`
			}
			if err := c.ShouldBindJSON(&body); err != nil {
				c.Status(http.StatusBadRequest)
				return
			}
			c.JSON(http.StatusOK, body.Participants)
		},
	)
	request := httptest.NewRequest(http.MethodPost, "/group/participant",
		strings.NewReader(`{"groupJid":"12345@g.us","participants":["+1 (202) 555-0101","123456@lid"],"action":"add"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != `["+12025550101@s.whatsapp.net","123456@lid"]` {
		t.Fatalf("unexpected participant response: %d %s", response.Code, response.Body.String())
	}
}
