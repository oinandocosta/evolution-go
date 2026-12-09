package transcription

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
)

var (
	ErrAudioFormat = errors.New("Envie um áudio OGG, MP3, WAV, AAC ou M4A.")
	ErrAudioDecode = errors.New("Não foi possível ler o áudio enviado.")
	ErrAudioLength = errors.New("Envie um áudio de até dois minutos.")
)

type VoiceTranscript struct {
	Text     string    `json:"text"`
	Segments []Segment `json:"segments"`
}

func (w *Whisper) Voice(ctx context.Context, file io.Reader) (VoiceTranscript, error) {
	result := VoiceTranscript{}
	var prefix [512]byte
	n, err := io.ReadFull(file, prefix[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return result, ErrAudioDecode
	}
	format := audioFormat(prefix[:n])
	if format == "" {
		return result, ErrAudioFormat
	}
	release, err := w.Acquire()
	if err != nil {
		return result, err
	}
	defer release()

	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-f", format}
	if format == "mov" {
		// MP4 audio can place its index after the samples and require seeking.
		args = append(args, "-protocol_whitelist", "cache,pipe", "-enable_drefs", "0", "-read_ahead_limit", "-1", "-i", "cache:pipe:0")
	} else {
		args = append(args, "-protocol_whitelist", "pipe", "-i", "pipe:0")
	}
	args = append(args, "-map", "0:a:0", "-vn", "-t", "121", "-ac", "1", "-ar", "16000", "-f", "s16le", "pipe:1")
	decoder := exec.CommandContext(ctx, "ffmpeg", args...)
	decoder.Stdin = io.MultiReader(bytes.NewReader(prefix[:n]), file)
	pcm, err := decoder.Output()
	switch {
	case ctx.Err() != nil:
		return result, ctx.Err()
	case errors.Is(err, exec.ErrNotFound):
		return result, err
	case err != nil || len(pcm) == 0:
		return result, ErrAudioDecode
	case len(pcm) > 120*SampleRate*2:
		return result, ErrAudioLength
	}
	result.Segments, err = w.Infer(ctx, pcm)
	if err != nil {
		return result, err
	}
	text := make([]string, 0, len(result.Segments))
	for _, part := range result.Segments {
		text = append(text, part.Text)
	}
	result.Text = strings.Join(text, " ")
	return result, nil
}

func audioFormat(prefix []byte) string {
	switch http.DetectContentType(prefix) {
	case "application/ogg", "audio/ogg":
		return "ogg"
	case "audio/wave":
		return "wav"
	case "audio/mpeg":
		return "mp3"
	}
	if len(prefix) >= 12 && string(prefix[4:8]) == "ftyp" {
		return "mov"
	}
	if len(prefix) >= 7 && prefix[0] == 0xff && prefix[1]&0xf6 == 0xf0 {
		return "aac"
	}
	// MPEG audio frame headers can be present without an ID3 prefix.
	if len(prefix) >= 4 && prefix[0] == 0xff && prefix[1]&0xe0 == 0xe0 {
		return "mp3"
	}
	return ""
}
