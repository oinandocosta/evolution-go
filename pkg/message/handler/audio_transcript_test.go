package message_handler

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
	"github.com/gin-gonic/gin"
)

func TestAudioTranscriptionAuthenticatesAndDecodesVoiceNote(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("voice note conversion requires the runtime ffmpeg binary")
	}
	whisperHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		defer r.MultipartForm.RemoveAll()
		wave, err := io.ReadAll(file)
		if err != nil || len(wave) < 44 || string(wave[:4]) != "RIFF" ||
			binary.LittleEndian.Uint32(wave[24:]) != 16000 || binary.LittleEndian.Uint16(wave[22:]) != 1 {
			t.Error("expected decoded mono PCM from the WhatsApp-style Opus file")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"segments":[{"start":0,"end":0.5,"text":"Mensagem de teste."}]}`))
	}))
	defer whisperHTTP.Close()
	whisper, err := transcription.NewWhisper(whisperHTTP.URL, "pt")
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	RegisterAudioTranscriptionRoute(router, func(c *gin.Context) {
		if c.GetHeader("apikey") != "fixture-key" {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
	}, whisper)
	var pcm [transcription.SampleRate]byte
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(i%368))
	}
	wav := append(transcription.WAVHeader(1, uint32(len(pcm))), pcm[:]...)
	encoder := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "wav", "-i", "pipe:0", "-c:a", "libopus", "-f", "ogg", "pipe:1")
	encoder.Stdin = bytes.NewReader(wav)
	ogg, err := encoder.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		key, prefix string
		audio       []byte
		status      int
	}{
		{key: "", audio: ogg, status: http.StatusUnauthorized},
		{key: "fixture-key", audio: []byte("not an audio file"), status: http.StatusUnsupportedMediaType},
		{key: "fixture-key", audio: ogg, status: http.StatusOK},
		{key: "fixture-key", audio: ogg, prefix: "data:audio/ogg;base64,", status: http.StatusOK},
	} {
		body, err := json.Marshal(voiceAudioRequest{MessageID: "test-message", Base64: test.prefix + base64.StdEncoding.EncodeToString(test.audio)})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/message/audio/transcribe", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("apikey", test.key)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("wrong status: %d (want %d): %s", response.Code, test.status, response.Body)
		}
		if test.status == http.StatusOK {
			var reply voiceTranscription
			if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil ||
				reply.MessageID != "test-message" || reply.Text != "Mensagem de teste." || len(reply.Segments) != 1 ||
				response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected response: %+v (%v)", reply, err)
			}
		}
	}
}
