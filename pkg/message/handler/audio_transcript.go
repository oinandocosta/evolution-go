package message_handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
	"github.com/gin-gonic/gin"
)

const voiceUploadLimit = 10 << 20

type voiceAudioRequest struct {
	MessageID string `json:"messageId,omitempty"`
	Base64    string `json:"base64" binding:"required"`
}

type voiceTranscription struct {
	MessageID string `json:"messageId,omitempty"`
	transcription.VoiceTranscript
}

func RegisterAudioTranscriptionRoute(router *gin.Engine, auth gin.HandlerFunc, whisper *transcription.Whisper) {
	router.POST("/message/audio/transcribe", auth, func(c *gin.Context) {
		transcribeAudio(c, whisper)
	})
}

// @Summary Transcrever um áudio de mensagem
// @Description Envie o arquivo do áudio recebido no webhook ou em downloadmedia. O EvoGo gera a transcrição com o serviço configurado no servidor. O arquivo deve ter até 10 MiB e 2 minutos. Use messageId para correlacionar a resposta.
// @Tags Message
// @Accept json
// @Produce json
// @Param apikey header string true "Chave da instância"
// @Param audio body voiceAudioRequest true "Base64 do evento de mídia ou data URL de downloadmedia. messageId é opcional."
// @Success 200 {object} voiceTranscription
// @Failure 400 {object} gin.H
// @Failure 401 {object} gin.H
// @Failure 413 {object} gin.H
// @Failure 415 {object} gin.H
// @Failure 422 {object} gin.H
// @Failure 429 {object} gin.H
// @Failure 502 {object} gin.H
// @Failure 503 {object} gin.H
// @Failure 504 {object} gin.H
// @Router /message/audio/transcribe [post]
func transcribeAudio(c *gin.Context, whisper *transcription.Whisper) {
	c.Header("Cache-Control", "no-store")
	if whisper == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "A transcrição não está configurada."})
		return
	}
	const maxBody = (voiceUploadLimit+2)/3*4 + (64 << 10)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	var input voiceAudioRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Envie um arquivo de até 10 MiB."})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Envie o áudio no campo base64."})
		}
		return
	}
	messageID := strings.TrimSpace(input.MessageID)
	if len(messageID) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "O campo messageId deve ter até 128 bytes."})
		return
	}
	encoded := strings.TrimSpace(input.Base64)
	if strings.HasPrefix(encoded, "data:") {
		prefix, payload, ok := strings.Cut(encoded, ",")
		if !ok || !strings.HasSuffix(prefix, ";base64") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Envie o áudio em base64 ou como data URL de áudio."})
			return
		}
		encoded = payload
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(voiceUploadLimit) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Envie um arquivo de até 10 MiB."})
		return
	}
	audio, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(audio) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "O campo base64 não contém um áudio válido."})
		return
	}
	if len(audio) > voiceUploadLimit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Envie um arquivo de até 10 MiB."})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 50*time.Second)
	defer cancel()
	result, err := whisper.Voice(ctx, bytes.NewReader(audio))
	if err == nil {
		c.JSON(http.StatusOK, voiceTranscription{MessageID: messageID, VoiceTranscript: result})
		return
	}
	status, message := http.StatusBadGateway, "O transcritor não conseguiu processar o áudio."
	switch {
	case errors.Is(err, transcription.ErrAudioFormat):
		status, message = http.StatusUnsupportedMediaType, err.Error()
	case errors.Is(err, transcription.ErrAudioDecode), errors.Is(err, transcription.ErrAudioLength):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, transcription.ErrBusy):
		status, message = http.StatusTooManyRequests, err.Error()
		c.Header("Retry-After", "5")
	case errors.Is(err, exec.ErrNotFound):
		status, message = http.StatusServiceUnavailable, "Conversor de áudio indisponível."
	case errors.Is(err, context.DeadlineExceeded):
		status, message = http.StatusGatewayTimeout, "A transcrição excedeu o tempo disponível."
	}
	c.JSON(status, gin.H{"error": message})
}
