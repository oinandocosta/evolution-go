package recording

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordingExpiresWithTranscriptStillAvailable(t *testing.T) {
	root := t.TempDir()
	store, err := New(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	capture, err := store.Begin("instance", "call")
	if err != nil {
		t.Fatal(err)
	}
	capture.Add(Operator, make([]byte, frameBytes))
	capture.Finish()
	deadline := before.Add(4 * time.Second)
	for capture.Status() == Saving && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if capture.Status() != Ready {
		t.Fatalf("recording did not finish: %s", capture.Status())
	}
	wav, info, err := store.Open("instance", "call")
	if err != nil {
		t.Fatal(err)
	}
	_ = wav.Close()
	if info.AudioExpiresAt == nil || info.AudioExpiresAt.Before(before.Add(24*time.Hour)) ||
		info.AudioExpiresAt.After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("unexpected expiration time: %v", info.AudioExpiresAt)
	}
	directory := store.directory("instance", "call")
	audioPath := filepath.Join(directory, "audio.wav")
	if err := os.WriteFile(filepath.Join(directory, audioExpirationFile),
		[]byte(time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, info, err = store.Open("instance", "call"); !errors.Is(err, ErrAudioExpired) || info.Status != Expired {
		t.Fatalf("expired recording was accessible: %+v (%v)", info, err)
	}
	if _, err := store.Transcript("instance", "call", true); !errors.Is(err, ErrAudioExpired) {
		t.Fatalf("started a new transcript for expired audio: %v", err)
	}
	store.running = directory
	if err := store.removeExpiredAudio(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(audioPath); err != nil {
		t.Fatalf("audio was removed during transcription: %v", err)
	}
	if err := saveTranscript(directory, Transcript{CallID: "call", Status: Ready, Segments: []Segment{{Text: "Teste."}}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(root, nil, "48h")
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.removeExpiredAudio(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(audioPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expired WAV not removed after restart: %v", err)
	}
	result, err := reopened.Transcript("instance", "call", false)
	if err != nil || result.Status != Ready || len(result.Segments) != 1 || result.Segments[0].Text != "Teste." {
		t.Fatalf("transcript not retained: %+v (%v)", result, err)
	}
	if _, err := reopened.Transcript("other-instance", "call", false); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("other instance received the retained transcript: %v", err)
	}
}

func TestAudioCleanupKeepsPreviouslyStoredRecordings(t *testing.T) {
	store, err := New(t.TempDir(), nil, "2h")
	if err != nil {
		t.Fatal(err)
	}
	for _, callID := range []string{"old", "new"} {
		directory := store.directory("instance", callID)
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "audio.wav"), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if callID == "new" {
			expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
			if err := os.WriteFile(filepath.Join(directory, audioExpirationFile), []byte(expires), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := store.removeExpiredAudio(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, callID := range []string{"old", "new"} {
		if _, err := os.Stat(filepath.Join(store.directory("instance", callID), "audio.wav")); err != nil {
			t.Fatalf("eligible audio %q removed: %v", callID, err)
		}
	}
}
