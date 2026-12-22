package transcription

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const SampleRate = 16000

var ErrBusy = errors.New("Já existe outra transcrição em processamento. Tente novamente em instantes.")

type RateLimitError struct {
	RetryAfter time.Duration
}

func (*RateLimitError) Error() string {
	return "o transcritor atingiu o limite de uso"
}

type Whisper struct {
	url      string
	language string
	model    string
	apiKey   string
	groq     bool
	http     *http.Client
	slot     chan struct{}
}

type WhisperConfig struct {
	Endpoint string
	Language string
	Model    string
	APIKey   string
}

type Segment struct {
	StartSeconds float64 `json:"startSeconds"`
	EndSeconds   float64 `json:"endSeconds"`
	Text         string  `json:"text"`
}

func NewWhisper(endpoint, language string) (*Whisper, error) {
	return NewWhisperWithConfig(WhisperConfig{Endpoint: endpoint, Language: language})
}

func NewWhisperWithConfig(config WhisperConfig) (*Whisper, error) {
	endpoint := strings.TrimSpace(config.Endpoint)
	model := strings.TrimSpace(config.Model)
	apiKey := strings.TrimSpace(config.APIKey)
	if (model == "") != (apiKey == "") {
		return nil, errors.New("configure o modelo e a chave do transcritor juntos")
	}
	if endpoint == "" && model == "" {
		return nil, nil
	}
	address, err := url.Parse(endpoint)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") ||
		address.Hostname() == "" || address.User != nil || address.Fragment != "" {
		return nil, errors.New("configure uma URL HTTP ou HTTPS para o transcritor")
	}
	if model == "" && strings.HasSuffix(strings.TrimSuffix(address.Path, "/"), "/audio/transcriptions") {
		return nil, errors.New("configure o modelo e a chave para usar a API de transcrição")
	}
	if model != "" && address.Scheme != "https" {
		return nil, errors.New("use HTTPS ao configurar uma chave do transcritor")
	}
	language := strings.TrimSpace(config.Language)
	if language == "" {
		language = "auto"
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Whisper{
		url: address.String(), language: language, model: model, apiKey: apiKey,
		groq: model != "" && strings.EqualFold(address.Hostname(), "api.groq.com"),
		slot: make(chan struct{}, 1),
		http: &http.Client{
			Transport: transport,
			Timeout:   5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (w *Whisper) Acquire() (func(), error) {
	select {
	case w.slot <- struct{}{}:
		return func() { <-w.slot }, nil
	default:
		return nil, ErrBusy
	}
}

func (w *Whisper) RecordingChunkSeconds() int {
	if w.groq {
		// Five minutes of mono PCM fit within Groq's 25 MB attachment limit.
		return 5 * 60
	}
	return 60
}

// Infer sends 16 kHz mono signed PCM to the explicitly configured media service.
// Its caller holds the inference slot for the entire job.
func (w *Whisper) Infer(ctx context.Context, pcm []byte) ([]Segment, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"language": w.language, "response_format": "verbose_json", "temperature": "0",
	}
	if w.model == "" {
		fields["token_timestamps"] = "false"
		fields["no_language_probabilities"] = "true"
		fields["no_timestamps"] = "false"
	} else {
		fields["model"] = w.model
		fields["timestamp_granularities[]"] = "segment"
		if strings.EqualFold(w.language, "auto") {
			delete(fields, "language")
		}
	}
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return nil, err
		}
	}
	file, err := writer.CreateFormFile("file", "voice.wav")
	if err != nil {
		return nil, err
	}
	if _, err := file.Write(WAVHeader(1, uint32(len(pcm)))); err != nil {
		return nil, err
	}
	if _, err := file.Write(pcm); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, &body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if w.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+w.apiKey)
	}
	response, err := w.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimitError{RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
	}
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("o transcritor rejeitou o áudio")
	}
	var result struct {
		Segments []struct {
			Start *float64 `json:"start"`
			End   *float64 `json:"end"`
			Text  string   `json:"text"`
		} `json:"segments"`
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&result)
	if err != nil || result.Segments == nil {
		return nil, errors.New("resposta inválida do transcritor")
	}
	duration := float64(len(pcm)) / (2 * SampleRate)
	parts := make([]Segment, 0, len(result.Segments))
	for _, item := range result.Segments {
		if item.Start == nil || item.End == nil {
			return nil, errors.New("o transcritor não retornou os tempos dos trechos")
		}
		text := strings.TrimSpace(item.Text)
		if text == "" || *item.End < *item.Start {
			continue
		}
		parts = append(parts, Segment{
			Text: text, StartSeconds: min(max(0, *item.Start), duration),
			EndSeconds: min(max(0, *item.End), duration),
		})
	}
	return parts, nil
}

func retryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if delay, err := time.ParseDuration(value + "s"); err == nil {
		return max(0, delay)
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(date))
	}
	return 0
}

func WAVHeader(channels uint16, bytes uint32) []byte {
	var header [44]byte
	copy(header[:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[4:], 36+bytes)
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], channels)
	binary.LittleEndian.PutUint32(header[24:], SampleRate)
	binary.LittleEndian.PutUint32(header[28:], SampleRate*uint32(channels)*2)
	binary.LittleEndian.PutUint16(header[32:], channels*2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	binary.LittleEndian.PutUint32(header[40:], bytes)
	return header[:]
}
