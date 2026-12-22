// Package recording stores opted-in call audio and transcripts by instance and call.
package recording

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

const (
	Recording = "recording"
	Saving    = "saving"
	Ready     = "ready"
	Partial   = "partial"
	Expired   = "expired"
	Empty     = "empty"
	Failed    = "failed"
)

type Store struct {
	root      string
	whisper   *transcription.Whisper
	retention time.Duration
	mu        sync.Mutex
	running   string
	retryAt   time.Time
}

func New(root string, whisper *transcription.Whisper, retention string) (*Store, error) {
	if root == "" {
		return nil, nil
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("VOIP_RECORDINGS_DIR deve ser um diretório absoluto")
	}
	keepFor := 24 * time.Hour
	if value := strings.TrimSpace(retention); value != "" {
		var err error
		keepFor, err = time.ParseDuration(value)
		if err != nil || keepFor < 0 {
			return nil, errors.New("VOIP_RECORDINGS_RETENTION deve ser uma duração como 24h ou 0 para retenção permanente")
		}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	return &Store{root: filepath.Clean(root), whisper: whisper, retention: keepFor}, nil
}

func opaqueID(id string) string {
	digest := sha256.Sum256([]byte(id))
	return hex.EncodeToString(digest[:])
}

func (s *Store) directory(instanceID, callID string) string {
	return filepath.Join(s.root, opaqueID(instanceID), opaqueID(callID))
}

type Info struct {
	CallID                 string     `json:"callId"`
	Channels               uint16     `json:"channels"`
	SampleRate             uint32     `json:"sampleRate"`
	Status                 string     `json:"status"`
	TranscriptionAvailable bool       `json:"transcriptionAvailable"`
	AudioExpiresAt         *time.Time `json:"audioExpiresAt,omitempty"`
}

func (s *Store) TranscriptionAvailable() bool {
	return s != nil && s.whisper != nil
}

func (s *Store) Open(instanceID, callID string) (*os.File, Info, error) {
	if s == nil {
		return nil, Info{}, fs.ErrNotExist
	}
	directory := s.directory(instanceID, callID)
	expiresAt, err := audioExpiration(directory)
	if err != nil {
		return nil, Info{}, err
	}
	info := Info{
		CallID: callID, Status: Ready, TranscriptionAvailable: s.TranscriptionAvailable(),
	}
	if !expiresAt.IsZero() {
		info.AudioExpiresAt = &expiresAt
		if !time.Now().Before(expiresAt) {
			info.Status, info.TranscriptionAvailable = Expired, false
			info.Channels, info.SampleRate = 2, sampleRate
			return nil, info, ErrAudioExpired
		}
	}
	audio, err := os.Open(filepath.Join(directory, "audio.wav"))
	if err != nil {
		return nil, Info{}, err
	}
	var header [wavHeaderLen]byte
	if _, err := audio.ReadAt(header[:], 0); err != nil {
		_ = audio.Close()
		return nil, Info{}, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:16]) != "WAVEfmt " {
		_ = audio.Close()
		return nil, Info{}, errors.New("formato de gravação inválido")
	}
	info.Channels = binary.LittleEndian.Uint16(header[22:])
	info.SampleRate = binary.LittleEndian.Uint32(header[24:])
	if _, err := os.Stat(filepath.Join(directory, "partial")); err == nil {
		info.Status = Partial
	}
	return audio, info, nil
}
