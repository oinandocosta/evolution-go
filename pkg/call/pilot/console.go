package pilot

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/purpshell/meowcaller"
)

const (
	writeTimeout = 5 * time.Second
	readTimeout  = 45 * time.Second
)

var phoneNumber = regexp.MustCompile(`^\+?[1-9][0-9]{1,14}$`)

type console struct {
	ctx    context.Context
	dial   func(context.Context, string) (voiceCall, error)
	offers chan voiceCall
}

type command struct {
	Action string `json:"action"`
	Number string `json:"number"`
	CallID string `json:"callId"`
}

type callState struct {
	Type           string `json:"type"`
	Phase          string `json:"phase"`
	Direction      string `json:"direction,omitempty"`
	CallID         string `json:"callId,omitempty"`
	Peer           string `json:"peer,omitempty"`
	SampleRate     int    `json:"sampleRate"`
	FrameSamples   int    `json:"frameSamples"`
	SentFrames     uint64 `json:"sentFrames"`
	ReceivedFrames uint64 `json:"receivedFrames"`
}

type consoleCall struct {
	call      voiceCall
	direction string
	audio     *audioBridge
}

func (c *consoleCall) startAudio() {
	c.audio = newAudioBridge()
	c.call.Receive(c.audio)
	c.call.Play(c.audio)
}

func (c *consoleCall) ended() bool {
	return c == nil || c.call.State() == meowcaller.CallPhaseEnded
}

func (c *consoleCall) snapshot() callState {
	state := callState{
		Type:         "state",
		Phase:        "idle",
		SampleRate:   meowcaller.SampleRate,
		FrameSamples: meowcaller.FrameSamples,
	}
	if c == nil {
		return state
	}

	state.CallID = c.call.ID()
	state.Direction = c.direction
	state.Peer = c.call.Peer().ToNonAD().String()
	switch c.call.State() {
	case meowcaller.CallPhaseCalling:
		state.Phase = "calling"
	case meowcaller.CallPhaseRinging:
		state.Phase = "ringing"
	case meowcaller.CallPhaseConnecting:
		state.Phase = "connecting"
	case meowcaller.CallPhaseActive:
		state.Phase = "active"
	case meowcaller.CallPhaseEnded:
		state.Phase = "ended"
	}
	if c.audio != nil {
		state.SentFrames = c.audio.sent.Load()
		state.ReceivedFrames = c.audio.received.Load()
	}
	return state
}

func (c *console) run(socket *websocket.Conn) {
	ctx, cancel := context.WithCancel(c.ctx)
	commands := make(chan command, 4)
	audio := make(chan []byte, 3)
	go readConsole(ctx, cancel, socket, commands, audio)

	var current *consoleCall
	defer func() {
		cancel()
		_ = socket.Close()
		// Only calls explicitly dialed or answered by this console belong to it.
		if !current.ended() && (current.direction == "outgoing" || current.audio != nil) {
			_ = current.call.Hangup()
		}
	}()

	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	var last callState
	for {
		state := current.snapshot()
		if state != last {
			_ = socket.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := socket.WriteJSON(state); err != nil {
				return
			}
			last = state
		}

		var playback <-chan []byte
		if !current.ended() && current.audio != nil {
			playback = current.audio.speaker
		}
		select {
		case <-ctx.Done():
			return
		case offer := <-c.offers:
			if current.ended() && offer.State() == meowcaller.CallPhaseRinging {
				current = &consoleCall{call: offer, direction: "incoming"}
			}
		case request := <-commands:
			if ctx.Err() != nil {
				return
			}
			var problem string
			current, problem = c.control(ctx, current, request)
			if problem != "" {
				_ = socket.SetWriteDeadline(time.Now().Add(writeTimeout))
				if err := socket.WriteJSON(map[string]string{"type": "error", "message": problem}); err != nil {
					return
				}
			}
		case frame := <-audio:
			if !current.ended() && current.audio != nil && current.call.State() == meowcaller.CallPhaseActive {
				current.audio.fromBrowser(frame)
			}
		case frame := <-playback:
			_ = socket.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := socket.WriteMessage(websocket.BinaryMessage, frame); err != nil {
				return
			}
		case <-ping.C:
			if err := socket.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				return
			}
		case <-tick.C:
		}
	}
}

func readConsole(ctx context.Context, cancel context.CancelFunc, socket *websocket.Conn, commands chan<- command, audio chan<- []byte) {
	defer cancel()
	_ = socket.SetReadDeadline(time.Now().Add(readTimeout))
	socket.SetPongHandler(func(string) error {
		return socket.SetReadDeadline(time.Now().Add(readTimeout))
	})

	for {
		kind, data, err := socket.ReadMessage()
		if err != nil {
			return
		}
		switch kind {
		case websocket.TextMessage:
			var request command
			if err := json.Unmarshal(data, &request); err != nil {
				return
			}
			select {
			case commands <- request:
			case <-ctx.Done():
				return
			}
		case websocket.BinaryMessage:
			if len(data) != frameBytes {
				return
			}
			select {
			case audio <- data:
			default:
			}
		}
	}
}

func (c *console) control(ctx context.Context, current *consoleCall, request command) (*consoleCall, string) {
	if request.Action == "dial" {
		if !current.ended() {
			return current, "Encerre a chamada atual antes de ligar."
		}
		number := strings.TrimSpace(request.Number)
		if !phoneNumber.MatchString(number) {
			return current, "Digite o telefone completo com o código do país."
		}

		dialCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		call, err := c.dial(dialCtx, number)
		if err != nil {
			return current, "A chamada não pôde ser iniciada no WhatsApp."
		}
		current = &consoleCall{call: call, direction: "outgoing"}
		if !current.ended() {
			current.startAudio()
		}
		return current, ""
	}

	if current.ended() || current.call.ID() != request.CallID {
		return current, "Essa chamada já foi encerrada."
	}
	ringing := current.direction == "incoming" && current.call.State() == meowcaller.CallPhaseRinging
	var err error
	switch request.Action {
	case "answer":
		if !ringing || current.audio != nil {
			return current, "A chamada já saiu do estado de espera."
		}
		current.startAudio()
		err = current.call.Answer()
		if err != nil {
			_ = current.call.Hangup()
		}
	case "reject":
		if !ringing || current.audio != nil {
			return current, "A chamada já saiu do estado de espera."
		}
		err = current.call.Reject()
	case "hangup":
		if ringing && current.audio == nil {
			return current, "Use Recusar para uma chamada que ainda está tocando."
		}
		err = current.call.Hangup()
	default:
		return current, "Comando de chamada desconhecido."
	}

	if err != nil {
		return current, "O WhatsApp não concluiu a ação."
	}
	return current, ""
}
