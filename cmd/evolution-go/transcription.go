package main

import (
	"os"
	"strings"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
	"github.com/gomessguii/logger"
)

func configuredTranscription() (messages, calls *transcription.Whisper) {
	language := os.Getenv("VOIP_TRANSCRIPTION_LANGUAGE")
	messageConfig := transcription.WhisperConfig{
		Endpoint: os.Getenv("VOIP_TRANSCRIPTION_URL"),
		Language: language,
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
		Language: language,
		Model:    strings.TrimSpace(os.Getenv("VOIP_RECORDINGS_TRANSCRIPTION_MODEL")),
		APIKey:   strings.TrimSpace(os.Getenv("VOIP_RECORDINGS_TRANSCRIPTION_API_KEY")),
	}
	if !callEndpointSet && callConfig.Model == "" && callConfig.APIKey == "" {
		// Preserve the shared local transcriber for existing installations.
		if messageConfig.Model == "" && messageConfig.APIKey == "" {
			return messages, messages
		}
		return messages, nil
	}

	calls, err = transcription.NewWhisperWithConfig(callConfig)
	if err != nil {
		logger.LogError("Invalid call transcription configuration: %v", err)
	}
	return messages, calls
}
