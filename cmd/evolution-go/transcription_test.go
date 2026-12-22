package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

func TestTranscriptionProvidersAreConfiguredPerAudioFlow(t *testing.T) {
	const (
		messageURL   = "VOIP_TRANSCRIPTION_URL"
		messageModel = "VOIP_TRANSCRIPTION_MODEL"
		messageKey   = "VOIP_TRANSCRIPTION_API_KEY"
		callURL      = "VOIP_RECORDINGS_TRANSCRIPTION_URL"
		callModel    = "VOIP_RECORDINGS_TRANSCRIPTION_MODEL"
		callKey      = "VOIP_RECORDINGS_TRANSCRIPTION_API_KEY"
		local        = "http://whisper:8080/inference"
		groq         = "https://api.groq.com/openai/v1/audio/transcriptions"
		openAI       = "https://api.openai.com/v1/audio/transcriptions"
	)
	for _, name := range []string{
		messageURL, messageModel, messageKey, "VOIP_TRANSCRIPTION_LANGUAGE",
		callURL, callModel, callKey, "VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE",
	} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name     string
		env      map[string]string
		messages bool
		calls    bool
		shared   bool
	}{
		{name: "disabled when unconfigured"},
		{name: "existing local configuration shared by both", env: map[string]string{messageURL: local}, messages: true, calls: true, shared: true},
		{name: "only hosted voice messages", env: map[string]string{messageURL: groq, messageModel: "whisper-large-v3", messageKey: "fixture"}, messages: true},
		{name: "only hosted call recordings", env: map[string]string{callURL: groq, callModel: "whisper-large-v3", callKey: "fixture"}, calls: true},
		{name: "local messages and hosted calls", env: map[string]string{messageURL: local, callURL: groq, callModel: "whisper-large-v3", callKey: "fixture"}, messages: true, calls: true},
		{name: "hosted messages and local calls", env: map[string]string{messageURL: groq, messageModel: "whisper-large-v3", messageKey: "fixture", callURL: local}, messages: true, calls: true},
		{name: "both hosted independently", env: map[string]string{messageURL: openAI, messageModel: "whisper-1", messageKey: "messages", callURL: groq, callModel: "whisper-large-v3", callKey: "calls"}, messages: true, calls: true},
		{name: "disable calls while keeping local messages", env: map[string]string{messageURL: local, callURL: ""}, messages: true},
		{name: "hosted message URL alone is not a local transcriber", env: map[string]string{messageURL: groq}},
		{name: "invalid hosted call config preserves local messages", env: map[string]string{messageURL: local, callURL: groq, callModel: "whisper-large-v3"}, messages: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for name, value := range tc.env {
				t.Setenv(name, value)
			}
			messages, calls := configuredTranscription()
			shared := messages != nil && messages == calls
			if (messages != nil) != tc.messages || (calls != nil) != tc.calls || shared != tc.shared {
				t.Fatalf("got messages=%t calls=%t shared=%t", messages != nil, calls != nil, shared)
			}
		})
	}
}

func TestTranscriptionLanguagesAreConfiguredPerAudioFlow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"segments":[{"start":0,"end":1,"text":%q}]}`,
			"language="+r.PostFormValue("language"))
	}))
	defer server.Close()

	t.Setenv("VOIP_TRANSCRIPTION_URL", server.URL+"/messages")
	t.Setenv("VOIP_TRANSCRIPTION_LANGUAGE", " pt ")
	for _, name := range []string{
		"VOIP_TRANSCRIPTION_MODEL", "VOIP_TRANSCRIPTION_API_KEY",
		"VOIP_RECORDINGS_TRANSCRIPTION_MODEL", "VOIP_RECORDINGS_TRANSCRIPTION_API_KEY",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("VOIP_RECORDINGS_TRANSCRIPTION_URL", "")
	if err := os.Unsetenv("VOIP_RECORDINGS_TRANSCRIPTION_URL"); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, callLanguage, wantCallLanguage string
		callEndpoint                         bool
	}{
		{name: "blank inherits the message language", callLanguage: " ", wantCallLanguage: "pt", callEndpoint: true},
		{name: "explicit call language", callLanguage: " en ", wantCallLanguage: "en", callEndpoint: true},
		{name: "explicit automatic detection", callLanguage: "auto", wantCallLanguage: "auto", callEndpoint: true},
		{name: "independent call language with shared local endpoint", callLanguage: "es", wantCallLanguage: "es"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE", tc.callLanguage)
			if tc.callEndpoint {
				t.Setenv("VOIP_RECORDINGS_TRANSCRIPTION_URL", server.URL+"/calls")
			}
			messages, calls := configuredTranscription()
			for _, flow := range []struct {
				name, language string
				client         *transcription.Whisper
			}{
				{name: "messages", language: "pt", client: messages},
				{name: "calls", language: tc.wantCallLanguage, client: calls},
			} {
				if flow.client == nil {
					t.Fatalf("%s transcriber was not configured", flow.name)
				}
				parts, err := flow.client.Infer(t.Context(), []byte{0, 0})
				if err != nil || len(parts) != 1 || parts[0].Text != "language="+flow.language {
					t.Fatalf("%s transcriber language = %v, err = %v, want %q", flow.name, parts, err, flow.language)
				}
			}
		})
	}
}
