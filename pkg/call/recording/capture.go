package recording

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/transcription"
)

const (
	sampleRate   = transcription.SampleRate
	frameSamples = 960
	frameBytes   = frameSamples * 2
	frameTime    = 60 * time.Millisecond
	maxFrames    = int64(time.Hour / frameTime)
	wavHeaderLen = 44
)

type Channel int

const (
	Operator Channel = iota
	Contact
)

type frame struct {
	channel Channel
	pcm     []byte
	at      time.Time
}

type Capture struct {
	mu      sync.Mutex
	frames  chan frame
	status  string
	partial bool
}

func (s *Store) Begin(instanceID, callID string) (*Capture, error) {
	target := s.directory(instanceID, callID)
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(parent, ".capture-")
	if err != nil {
		return nil, err
	}
	capture := &Capture{frames: make(chan frame, 64), status: Recording}
	go capture.save(work, target, s.retention)
	return capture, nil
}

// Add accepts ownership of pcm. The audio bridge never waits for disk I/O.
func (c *Capture) Add(channel Channel, pcm []byte) {
	if c == nil || len(pcm) != frameBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status != Recording {
		return
	}
	select {
	case c.frames <- frame{channel, pcm, time.Now()}:
	default:
		c.partial = true
	}
}

func (c *Capture) Status() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Finish stops capture and lets the writer publish the file asynchronously.
func (c *Capture) Finish() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status == Recording {
		c.status = Saving
		close(c.frames)
	}
}

func (c *Capture) save(work, target string, retention time.Duration) {
	status := c.write(work, target, retention)
	if status != Ready && status != Partial {
		_ = os.RemoveAll(work)
	}
	c.mu.Lock()
	c.status = status
	c.mu.Unlock()
}

func (c *Capture) write(work, target string, retention time.Duration) string {
	var tracks [2]*os.File
	for i, name := range []string{"operator.pcm", "contact.pcm"} {
		file, err := os.OpenFile(filepath.Join(work, name), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return Failed
		}
		defer file.Close()
		tracks[i] = file
	}
	var origin time.Time
	var next [2]int64
	var capped bool
	for item := range c.frames {
		if origin.IsZero() {
			origin = item.at
		}
		slot := max(int64(item.at.Sub(origin)/frameTime), next[item.channel])
		if slot >= maxFrames {
			capped = true
			continue
		}
		if _, err := tracks[item.channel].WriteAt(item.pcm, slot*frameBytes); err != nil {
			return Failed
		}
		next[item.channel] = slot + 1
	}
	frames := max(next[0], next[1])
	if frames == 0 {
		return Empty
	}
	if err := writeStereo(filepath.Join(work, "audio.wav"), tracks, frames); err != nil {
		return Failed
	}
	for _, track := range tracks {
		if err := errors.Join(track.Close(), os.Remove(track.Name())); err != nil {
			return Failed
		}
	}
	status := Ready
	c.mu.Lock()
	partial := c.partial || capped
	c.mu.Unlock()
	if partial {
		if err := os.WriteFile(filepath.Join(work, "partial"), nil, 0600); err != nil {
			return Failed
		}
		status = Partial
	}
	if retention > 0 {
		expiresAt := time.Now().Add(retention).UTC().Format(time.RFC3339Nano)
		if err := os.WriteFile(filepath.Join(work, audioExpirationFile), []byte(expiresAt), 0600); err != nil {
			return Failed
		}
	}
	if err := os.Rename(work, target); err != nil {
		return Failed
	}
	return status
}

func writeStereo(path string, tracks [2]*os.File, frames int64) (result error) {
	output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, output.Close()) }()
	if _, err := output.Write(transcription.WAVHeader(2, uint32(frames*frameBytes*2))); err != nil {
		return err
	}
	var pcm [2][frameBytes]byte
	var stereo [frameBytes * 2]byte
	for index := int64(0); index < frames; index++ {
		for channel, source := range tracks {
			clear(pcm[channel][:])
			if _, err := source.ReadAt(pcm[channel][:], frameBytes*index); err != nil && !errors.Is(err, io.EOF) {
				return err
			}
		}
		for sample := range frameSamples {
			copy(stereo[sample*4:], pcm[0][sample*2:sample*2+2])
			copy(stereo[sample*4+2:], pcm[1][sample*2:sample*2+2])
		}
		if _, err := output.Write(stereo[:]); err != nil {
			return err
		}
	}
	return output.Sync()
}
