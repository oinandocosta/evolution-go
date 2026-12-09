package transcription

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

func TestHostedWhisperTranscribesWithSegmentTimes(t *testing.T) {
	const key = "fixture-key"
	pcm := make([]byte, SampleRate)
	copy(pcm, []byte{1, 0, 2, 0})
	wav := append(WAVHeader(1, uint32(len(pcm))), pcm...)

	for _, tc := range []struct {
		name     string
		path     string
		model    string
		language string
	}{
		{name: "groq", path: "/openai/v1/audio/transcriptions", model: "whisper-large-v3", language: "pt"},
		{name: "openai", path: "/v1/audio/transcriptions", model: "whisper-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantForm := url.Values{
				"model":                     {tc.model},
				"response_format":           {"verbose_json"},
				"temperature":               {"0"},
				"timestamp_granularities[]": {"segment"},
			}
			if tc.language != "" {
				wantForm.Set("language", tc.language)
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Error("unexpected transcription route")
				}
				if r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("missing provider authentication")
				}
				file, header, err := r.FormFile("file")
				if err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				defer r.MultipartForm.RemoveAll()
				defer file.Close()
				if !reflect.DeepEqual(r.MultipartForm.Value, map[string][]string(wantForm)) {
					t.Errorf("multipart fields = %v, want %v", r.MultipartForm.Value, wantForm)
				}
				got, err := io.ReadAll(file)
				if err != nil || header.Filename != "voice.wav" || !bytes.Equal(got, wav) {
					t.Error("unexpected WAV payload")
				}
				_, _ = io.WriteString(w, `{"text":"Olá","segments":[{"start":0.1,"end":0.4,"text":" Olá "}]}`)
			}))
			defer server.Close()

			whisper, err := NewWhisperWithConfig(WhisperConfig{
				Endpoint: server.URL + tc.path, Language: tc.language, Model: tc.model, APIKey: key,
			})
			if err != nil {
				t.Fatal(err)
			}
			whisper.http.Transport = server.Client().Transport
			got, err := whisper.Infer(t.Context(), pcm)
			if err != nil {
				t.Fatal(err)
			}
			want := []Segment{{StartSeconds: 0.1, EndSeconds: 0.4, Text: "Olá"}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("segments = %#v, want %#v", got, want)
			}
		})
	}
}

func TestHostedWhisperRejectsIncompleteOrUnencryptedConfig(t *testing.T) {
	for _, config := range []WhisperConfig{
		{Endpoint: "https://example.com/transcriptions", APIKey: "fixture-key"},
		{Endpoint: "https://example.com/transcriptions", Model: "whisper-1"},
		{Endpoint: "http://example.com/transcriptions", Model: "whisper-1", APIKey: "fixture-key"},
		{Model: "whisper-1", APIKey: "fixture-key"},
	} {
		if whisper, err := NewWhisperWithConfig(config); err == nil || whisper != nil {
			t.Error("accepted incomplete or unencrypted configuration")
		}
	}
}
