package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	audioExpirationFile  = "audio.expires"
	audioCleanupInterval = 5 * time.Minute
)

var ErrAudioExpired = errors.New("O prazo para baixar ou ouvir esta gravação terminou.")

func audioExpiration(directory string) (time.Time, error) {
	content, err := os.ReadFile(filepath.Join(directory, audioExpirationFile))
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339Nano, string(content))
}

// RunCleanup removes expired WAV files, including recordings made before a restart.
func (s *Store) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(audioCleanupInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.removeExpiredAudio(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("VoIP recording cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Store) removeExpiredAudio(ctx context.Context, now time.Time) error {
	var cleanupErr error
	walkErr := filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
			return nil
		}
		if !entry.IsDir() || path == s.root {
			return nil
		}
		if _, err := hex.DecodeString(entry.Name()); len(entry.Name()) != sha256.Size*2 || err != nil {
			return fs.SkipDir
		}
		if filepath.Dir(path) == s.root {
			return nil
		}
		if err := s.removeExpiredWAV(path, now); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
		return fs.SkipDir
	})
	return errors.Join(cleanupErr, walkErr)
}

func (s *Store) removeExpiredWAV(directory string, now time.Time) error {
	expiresAt, err := audioExpiration(directory)
	if err != nil || expiresAt.IsZero() || now.Before(expiresAt) {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == directory {
		return nil
	}
	err = os.Remove(filepath.Join(directory, "audio.wav"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
