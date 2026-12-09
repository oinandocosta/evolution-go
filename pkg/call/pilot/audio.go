package pilot

import (
	"encoding/binary"
	"io"
	"math"
	"sync/atomic"

	"github.com/evolution-foundation/evolution-go/pkg/call/recording"
	"github.com/purpshell/meowcaller"
)

const frameBytes = meowcaller.FrameSamples * 2

// audioBridge carries 60 ms frames of signed 16-bit little-endian PCM over the
// socket and converts them to/from MeowCaller's 16 kHz mono float32 samples.
type audioBridge struct {
	microphone chan []byte
	speaker    chan []byte
	closed     atomic.Bool
	sent       atomic.Uint64
	received   atomic.Uint64
	capture    *recording.Capture
}

func newAudioBridge(capture *recording.Capture) *audioBridge {
	return &audioBridge{
		microphone: make(chan []byte, 3),
		speaker:    make(chan []byte, 3),
		capture:    capture,
	}
}

func (a *audioBridge) fromBrowser(pcm []byte) {
	if len(pcm) != frameBytes || a.closed.Load() {
		return
	}
	// Keep the microphone track even if the relay's live queue is full.
	a.capture.Add(recording.Operator, pcm)
	select {
	case a.microphone <- pcm:
	default:
	}
}

func (a *audioBridge) ReadFrame() ([]float32, error) {
	if a.closed.Load() {
		return nil, io.EOF
	}
	select {
	case pcm := <-a.microphone:
		frame := make([]float32, meowcaller.FrameSamples)
		for i := range frame {
			frame[i] = float32(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
		}
		a.sent.Add(1)
		return frame, nil
	default:
		return make([]float32, meowcaller.FrameSamples), nil
	}
}

func (a *audioBridge) WriteFrame(frame []float32) error {
	if len(frame) != meowcaller.FrameSamples || a.closed.Load() {
		return nil
	}
	pcm := make([]byte, frameBytes)
	for i, sample := range frame {
		if math.IsNaN(float64(sample)) {
			continue
		}
		value := max(-32768, min(32767, sample*32768))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(value)))
	}
	a.capture.Add(recording.Contact, pcm)
	select {
	case a.speaker <- pcm:
		a.received.Add(1)
	default:
	}
	return nil
}

func (a *audioBridge) Close() error {
	a.closed.Store(true)
	return nil
}
