package pilot

import (
	"errors"
	"io/fs"
	"net/http"

	"github.com/evolution-foundation/evolution-go/pkg/call/recording"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/evolution-foundation/evolution-go/pkg/transcription"
	"github.com/gin-gonic/gin"
)

func (p *Pilot) registerRecordings(routes *gin.RouterGroup, resolve func(*gin.Context) *instance_model.Instance) {
	scope := func(handler func(*gin.Context, string)) gin.HandlerFunc {
		return func(c *gin.Context) {
			if instance := resolve(c); instance != nil {
				handler(c, instance.Id)
			}
		}
	}
	routes.GET("/recordings/:callId", scope(p.recordingInfo))
	routes.GET("/recordings/:callId/audio", scope(p.recordingAudio))
	routes.GET("/recordings/:callId/transcript", scope(p.recordingTranscript))
	routes.POST("/recordings/:callId/transcript", scope(p.recordingTranscript))
}

func recordingError(c *gin.Context, err error) {
	status, message := http.StatusInternalServerError, "Não foi possível abrir o arquivo da chamada."
	switch {
	case errors.Is(err, fs.ErrNotExist):
		status, message = http.StatusNotFound, "Gravação não encontrada."
	case errors.Is(err, recording.ErrAudioExpired):
		status, message = http.StatusGone, err.Error()
	case errors.Is(err, recording.ErrTranscriptionDisabled):
		status, message = http.StatusServiceUnavailable, err.Error()
	case errors.Is(err, transcription.ErrBusy):
		status, message = http.StatusTooManyRequests, err.Error()
		c.Header("Retry-After", "5")
	}
	c.JSON(status, pilotError{Error: message})
}

// @Summary Consultar a gravação de uma chamada
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave da instância"
// @Param callId path string true "ID da chamada"
// @Success 200 {object} recording.Info
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Router /call/pilot/recordings/{callId} [get]
func (p *Pilot) recordingInfo(c *gin.Context, instanceID string) {
	audio, info, err := p.recordings.Open(instanceID, c.Param("callId"))
	if err != nil && !errors.Is(err, recording.ErrAudioExpired) {
		recordingError(c, err)
		return
	}
	if audio != nil {
		_ = audio.Close()
	}
	c.JSON(http.StatusOK, info)
}

// @Summary Baixar áudio estéreo de uma chamada
// @Description WAV PCM de 16 kHz. Operador no canal esquerdo e contato no canal direito.
// @Tags Call
// @Produce audio/wav
// @Param apikey header string true "Chave da instância"
// @Param callId path string true "ID da chamada"
// @Success 200 {file} file
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Failure 410 {object} pilotError
// @Router /call/pilot/recordings/{callId}/audio [get]
func (p *Pilot) recordingAudio(c *gin.Context, instanceID string) {
	audio, _, err := p.recordings.Open(instanceID, c.Param("callId"))
	if err != nil {
		recordingError(c, err)
		return
	}
	defer audio.Close()
	stat, err := audio.Stat()
	if err != nil {
		recordingError(c, err)
		return
	}
	c.Header("Content-Type", "audio/wav")
	c.Header("Content-Disposition", "attachment; filename=ligacao.wav")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, "ligacao.wav", stat.ModTime(), audio)
}

// @Summary Consultar ou iniciar transcrição de chamada
// @Description GET consulta por callId. POST inicia em segundo plano, se houver áudio disponível e um transcritor configurado. A transcrição pronta permanece disponível após a expiração do áudio.
// @Tags Call
// @Produce json
// @Param apikey header string true "Chave da instância"
// @Param callId path string true "ID da chamada"
// @Success 200 {object} recording.Transcript
// @Success 202 {object} recording.Transcript
// @Failure 401 {object} pilotError
// @Failure 404 {object} pilotError
// @Failure 410 {object} pilotError
// @Failure 429 {object} pilotError
// @Failure 503 {object} pilotError
// @Router /call/pilot/recordings/{callId}/transcript [get]
// @Router /call/pilot/recordings/{callId}/transcript [post]
func (p *Pilot) recordingTranscript(c *gin.Context, instanceID string) {
	result, err := p.recordings.Transcript(instanceID, c.Param("callId"), c.Request.Method == http.MethodPost)
	if err != nil {
		recordingError(c, err)
		return
	}
	status := http.StatusOK
	if c.Request.Method == http.MethodPost && result.Status == recording.Processing {
		status = http.StatusAccepted
	}
	c.JSON(status, result)
}
