package main

import (
	"os"
	"strings"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
	"github.com/gomessguii/logger"
)

func configuredTranscription() (messages, calls *transcription.Whisper) {
	messageConfig := transcription.WhisperConfig{
		Endpoint: os.Getenv("VOIP_TRANSCRIPTION_URL"),
		Language: strings.TrimSpace(os.Getenv("VOIP_TRANSCRIPTION_LANGUAGE")),
		Model:    strings.TrimSpace(os.Getenv("VOIP_TRANSCRIPTION_MODEL")),
		APIKey:   strings.TrimSpace(os.Getenv("VOIP_TRANSCRIPTION_API_KEY")),
	}
	var err error
	messages, err = transcription.NewWhisperWithConfig(messageConfig)
	if err != nil {
		logger.LogError("Invalid voice message transcription configuration: %v", err)
	}

	callEndpoint, callEndpointSet := os.LookupEnv("VOIP_RECORDINGS_TRANSCRIPTION_URL")
	callConfig := transcription.WhisperConfig{
		Endpoint: callEndpoint,
		Language: strings.TrimSpace(os.Getenv("VOIP_RECORDINGS_TRANSCRIPTION_LANGUAGE")),
		Model:    strings.TrimSpace(os.Getenv("VOIP_RECORDINGS_TRANSCRIPTION_MODEL")),
		APIKey:   strings.TrimSpace(os.Getenv("VOIP_RECORDINGS_TRANSCRIPTION_API_KEY")),
	}
	if callConfig.Language == "" {
		callConfig.Language = messageConfig.Language
	}
	if !callEndpointSet && callConfig.Model == "" && callConfig.APIKey == "" {
		// Existing installations can use the local message endpoint for calls.
		if messageConfig.Model != "" || messageConfig.APIKey != "" {
			return messages, nil
		}
		if messages == nil || callConfig.Language == messageConfig.Language {
			return messages, messages
		}
		callConfig.Endpoint = messageConfig.Endpoint
	}

	calls, err = transcription.NewWhisperWithConfig(callConfig)
	if err != nil {
		logger.LogError("Invalid call transcription configuration: %v", err)
	}
	return messages, calls
}
