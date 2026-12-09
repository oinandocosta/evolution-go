package main

import (
	"os"
	"testing"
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
	for _, name := range []string{messageURL, messageModel, messageKey, callURL, callModel, callKey} {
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
