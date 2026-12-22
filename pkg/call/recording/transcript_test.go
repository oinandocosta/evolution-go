package recording

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

func TestRecordingRetriesOnlyTheRateLimitedChunk(t *testing.T) {
	type upload struct {
		sample uint16
		at     time.Time
	}
	uploads := make(chan upload, 8)
	var contactAttempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		defer r.MultipartForm.RemoveAll()
		var wav [wavHeaderLen + 2]byte
		if _, err := io.ReadFull(file, wav[:]); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		sample := binary.LittleEndian.Uint16(wav[wavHeaderLen:])
		uploads <- upload{sample: sample, at: time.Now()}
		if sample == 2000 && contactAttempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `{"segments":[{"start":0.01,"end":0.04,"text":"Teste."}]}`)
	}))
	defer server.Close()
	whisper, err := transcription.NewWhisper(server.URL, "pt")
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(t.TempDir(), whisper, "")
	if err != nil {
		t.Fatal(err)
	}
	const instanceID, callID = "instance", "call"
	directory := store.directory(instanceID, callID)
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	chunkBytes := sampleRate * 4 * whisper.RecordingChunkSeconds()
	pcm := make([]byte, chunkBytes+2*frameBytes)
	binary.LittleEndian.PutUint16(pcm, 1000)
	binary.LittleEndian.PutUint16(pcm[2:], 2000)
	binary.LittleEndian.PutUint16(pcm[chunkBytes:], 3000)
	wav := append(transcription.WAVHeader(2, uint32(len(pcm))), pcm...)
	if err := os.WriteFile(filepath.Join(directory, "audio.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	if result, err := store.Transcript(instanceID, callID, true); err != nil || result.Status != Processing {
		t.Fatalf("start: %+v (%v)", result, err)
	}
	var sawWait bool
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		result, err := store.Transcript(instanceID, callID, false)
		if err != nil || result.Status == Failed {
			t.Fatalf("transcription failed: %+v (%v)", result, err)
		}
		if result.Status == Processing && result.RetryAt.After(time.Now()) {
			sawWait = true
		}
		if result.Status != Ready {
			continue
		}
		if !sawWait || !result.RetryAt.IsZero() || len(uploads) != 4 || len(result.Segments) != 3 {
			t.Fatalf("unexpected result after retry: %+v, %d uploads, waiting=%t", result, len(uploads), sawWait)
		}
		first, rejected, retried, last := <-uploads, <-uploads, <-uploads, <-uploads
		if first.sample != 1000 || rejected.sample != 2000 || retried.sample != 2000 || last.sample != 3000 ||
			retried.at.Sub(rejected.at) < 2*time.Second {
			t.Fatalf("unexpected retry order or delay: %+v %+v %+v %+v", first, rejected, retried, last)
		}
		if result.Segments[0].Speaker != "operator" || result.Segments[1].Speaker != "contact" ||
			result.Segments[2].StartSeconds != 60.01 {
			t.Fatalf("call channels or timestamp offset changed: %+v", result)
		}
		return
	}
	t.Fatal("transcription did not resume after the provider limit")
}

func TestRecordedChannelsTranscribeSeparately(t *testing.T) {
	var uploads atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inference" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		index := uploads.Add(1)
		if index == 1 {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-time.After(4 * time.Second):
				t.Error("transcription request did not unblock")
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		defer r.MultipartForm.RemoveAll()
		wav, err := io.ReadAll(file)
		if err != nil || len(wav) < 46 || binary.LittleEndian.Uint16(wav[22:]) != 1 ||
			r.FormValue("language") != "pt" || r.FormValue("response_format") != "verbose_json" {
			t.Error("expected a mono WAV and timestamped transcription")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		sample := binary.LittleEndian.Uint16(wav[44:])
		start, speech := .02, "Olá, posso ajudar?"
		if sample == 2000 {
			start, speech = 0, "Bom dia."
		} else if sample != 1000 {
			t.Errorf("unexpected channel sample: %d", sample)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"segments": []map[string]any{
			{"start": start, "end": .06, "text": speech},
		}})
	}))
	defer server.Close()
	root := t.TempDir()
	whisper, err := transcription.NewWhisper(server.URL+"/inference", "pt")
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(root, whisper, "")
	if err != nil {
		t.Fatal(err)
	}
	capture, err := store.Begin("test-instance", "../test-call")
	if err != nil {
		t.Fatal(err)
	}
	for index, channel := range []Channel{Operator, Contact} {
		pcm := make([]byte, frameBytes)
		binary.LittleEndian.PutUint16(pcm, uint16(1000*(index+1)))
		capture.frames <- frame{channel: channel, pcm: pcm, at: time.Unix(1, 0)}
	}
	if _, _, err := store.Open("test-instance", "../test-call"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unfinished recording was accessible: %v", err)
	}
	capture.Finish()
	deadline := time.Now().Add(4 * time.Second)
	for capture.Status() == Saving && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if capture.Status() != Ready {
		t.Fatalf("recording did not finish: %s", capture.Status())
	}
	wav, info, err := store.Open("test-instance", "../test-call")
	if err != nil {
		t.Fatal(err)
	}
	_ = wav.Close()
	if info.Channels != 2 || info.SampleRate != 16000 {
		t.Fatalf("unexpected WAV metadata: %+v", info)
	}
	if _, err := store.Transcript("another-instance", "../test-call", true); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cross-instance transcript access: %v", err)
	}
	for range 2 {
		result, err := store.Transcript("test-instance", "../test-call", true)
		if err != nil || result.Status != Processing {
			close(release)
			t.Fatalf("start: %+v (%v)", result, err)
		}
	}
	close(release)
	for time.Now().Before(deadline) {
		result, err := store.Transcript("test-instance", "../test-call", false)
		if err != nil || result.Status == Failed {
			t.Fatalf("transcription failed: %+v (%v)", result, err)
		}
		if result.Status == Ready {
			if len(result.Segments) != 2 || result.Segments[0].Speaker != "contact" || result.Segments[1].Speaker != "operator" ||
				result.Segments[1].StartSeconds != .02 || result.Segments[1].Text != "Olá, posso ajudar?" || uploads.Load() != 2 {
				t.Fatalf("unexpected transcript: %+v", result)
			}
			offline, err := New(root, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			persisted, err := offline.Transcript("test-instance", "../test-call", false)
			if err != nil || persisted.Status != Ready || len(persisted.Segments) != 2 {
				t.Fatalf("transcript not restored: %+v (%v)", persisted, err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transcription did not finish")
}

func TestExtractChannelTrimsSilenceWithTimestampOffset(t *testing.T) {
	stereo := make([]byte, sampleRate*4*2)
	mono := make([]byte, len(stereo)/2)
	binary.LittleEndian.PutUint16(stereo[sampleRate*4+2:], 3000)

	pcm, _ := extractChannel(stereo, mono, 0)
	if len(pcm) != 0 {
		t.Fatal("the silent left channel would be sent for inference")
	}
	pcm, offset := extractChannel(stereo, mono, 1)
	padding := sampleRate * 2 / 4
	if offset != sampleRate*2-padding || len(pcm) != 2*padding+2 || binary.LittleEndian.Uint16(pcm[padding:]) != 3000 {
		t.Fatalf("trimmed channel has offset %d and %d bytes", offset, len(pcm))
	}
}
