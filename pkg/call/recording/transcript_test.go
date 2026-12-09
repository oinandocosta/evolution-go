package recording

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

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
