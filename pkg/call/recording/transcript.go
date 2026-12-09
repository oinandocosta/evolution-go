package recording

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

const (
	Processing = "processing"
	Idle       = "idle"
)

var (
	ErrTranscriptionDisabled = errors.New("A transcrição não está configurada.")
)

type Segment struct {
	Speaker      string  `json:"speaker"`
	StartSeconds float64 `json:"startSeconds"`
	EndSeconds   float64 `json:"endSeconds"`
	Text         string  `json:"text"`
}

type Transcript struct {
	CallID   string    `json:"callId"`
	Status   string    `json:"status"`
	Segments []Segment `json:"segments,omitempty"`
}

// Transcript returns a single recording's status. A start request is idempotent
// while that recording is being transcribed or already has a result.
func (s *Store) Transcript(instanceID, callID string, start bool) (Transcript, error) {
	if s == nil {
		return Transcript{}, fs.ErrNotExist
	}
	directory := s.directory(instanceID, callID)
	s.mu.Lock()
	defer s.mu.Unlock()
	result := Transcript{CallID: callID, Status: Idle}
	data, err := os.ReadFile(filepath.Join(directory, "transcript.json"))
	switch {
	case err == nil:
		err = json.Unmarshal(data, &result)
		return result, err
	case !errors.Is(err, fs.ErrNotExist):
		return Transcript{}, err
	}
	if s.running == directory {
		result.Status = Processing
		return result, nil
	}
	audio, _, err := s.Open(instanceID, callID)
	if err != nil {
		return Transcript{}, err
	}
	_ = audio.Close()
	if !start {
		if _, err := os.Stat(filepath.Join(directory, "transcript.failed")); err == nil {
			result.Status = Failed
		}
		return result, nil
	}
	if s.whisper == nil {
		return Transcript{}, ErrTranscriptionDisabled
	}
	release, err := s.whisper.Acquire()
	if err != nil {
		return Transcript{}, err
	}
	s.running = directory
	go s.run(directory, callID, release)
	result.Status = Processing
	return result, nil
}

func (s *Store) run(directory, callID string, release func()) {
	defer func() {
		s.mu.Lock()
		s.running = ""
		release()
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	segments, err := segmentsFromRecording(ctx, s.whisper, filepath.Join(directory, "audio.wav"))
	if err == nil {
		err = saveTranscript(directory, Transcript{CallID: callID, Status: Ready, Segments: segments})
	}
	if err != nil {
		_ = os.WriteFile(filepath.Join(directory, "transcript.failed"), nil, 0600)
	} else {
		_ = os.Remove(filepath.Join(directory, "transcript.failed"))
	}
}

func saveTranscript(directory string, result Transcript) error {
	file, err := os.CreateTemp(directory, ".transcript-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(result), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(directory, "transcript.json"))
}

func segmentsFromRecording(ctx context.Context, whisper *transcription.Whisper, path string) ([]Segment, error) {
	const chunkBytes = sampleRate * 4 * 60
	audio, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer audio.Close()
	var header [wavHeaderLen]byte
	if _, err := io.ReadFull(audio, header[:]); err != nil {
		return nil, err
	}
	if string(header[8:12]) != "WAVE" || binary.LittleEndian.Uint16(header[22:]) != 2 {
		return nil, errors.New("formato de gravação inválido")
	}
	remaining := int(binary.LittleEndian.Uint32(header[40:]))
	if remaining%4 != 0 {
		return nil, errors.New("tamanho da gravação inválido")
	}
	stereo := make([]byte, min(remaining, chunkBytes))
	mono := make([]byte, len(stereo)/2)
	var segments []Segment
	var offset float64
	for remaining > 0 {
		size := min(remaining, chunkBytes)
		if _, err := io.ReadFull(audio, stereo[:size]); err != nil {
			return nil, err
		}
		duration := float64(size) / (4 * sampleRate)
		for channel, speaker := range []string{"operator", "contact"} {
			pcm, start := extractChannel(stereo[:size], mono[:size/2], channel)
			if len(pcm) == 0 {
				continue
			}
			parts, err := whisper.Infer(ctx, pcm)
			if err != nil {
				return nil, err
			}
			startTime := offset + float64(start)/(2*sampleRate)
			for _, part := range parts {
				segments = append(segments, Segment{
					Speaker: speaker, Text: part.Text,
					StartSeconds: startTime + part.StartSeconds,
					EndSeconds:   startTime + part.EndSeconds,
				})
			}
		}
		remaining -= size
		offset += duration
	}
	sort.SliceStable(segments, func(i, j int) bool { return segments[i].StartSeconds < segments[j].StartSeconds })
	return segments, nil
}

// Trim digital silence at the edges while leaving 250 ms of context for the recognizer.
func extractChannel(stereo, mono []byte, channel int) ([]byte, int) {
	const padding = sampleRate * 2 / 4
	first, end := len(mono), 0
	for index := 0; index < len(mono); index += 2 {
		sample := stereo[index*2+channel*2:][:2]
		copy(mono[index:], sample)
		if sample[0] != 0 || sample[1] != 0 {
			first = min(index, first)
			end = index + 2
		}
	}
	if end == 0 {
		return nil, 0
	}
	start := max(0, first-padding)
	return mono[start:min(len(mono), end+padding)], start
}
