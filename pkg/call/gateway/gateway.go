// Package gateway routes an Evolution GO voice session to authenticated operators.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	requestTimeout = 5 * time.Second
	socketTimeout  = 45 * time.Second
	frameBytes     = 1920
)

var numberPattern = regexp.MustCompile(`^\+?[1-9][0-9]{1,14}$`)

type Instance struct {
	URL    string `json:"url"`
	APIKey string `json:"apiKey"`
}

type Contact struct {
	Name        string `json:"name,omitempty"`
	ReferenceID string `json:"referenceId,omitempty"`
}

type Assignment struct {
	OperatorID string  `json:"operatorId"`
	Contact    Contact `json:"contact"`
}

type DialRequest struct {
	InstanceID string `json:"instanceId"`
	OperatorID string `json:"operatorId"`
	Number     string `json:"number"`
}

type State struct {
	Type                   string   `json:"type"`
	InstanceID             string   `json:"instanceId"`
	Phase                  string   `json:"phase"`
	Direction              string   `json:"direction,omitempty"`
	CallID                 string   `json:"callId,omitempty"`
	Peer                   string   `json:"peer,omitempty"`
	Number                 string   `json:"number,omitempty"`
	ContactName            string   `json:"contactName,omitempty"`
	StartedAt              string   `json:"startedAt,omitempty"`
	ConnectedAt            string   `json:"connectedAt,omitempty"`
	EndedAt                string   `json:"endedAt,omitempty"`
	DurationSeconds        int64    `json:"durationSeconds"`
	SampleRate             int      `json:"sampleRate"`
	FrameSamples           int      `json:"frameSamples"`
	SentFrames             uint64   `json:"sentFrames"`
	ReceivedFrames         uint64   `json:"receivedFrames"`
	RecordingAvailable     bool     `json:"recordingAvailable,omitempty"`
	RecordingStatus        string   `json:"recordingStatus,omitempty"`
	TranscriptionAvailable bool     `json:"transcriptionAvailable,omitempty"`
	Ready                  bool     `json:"ready"`
	Available              bool     `json:"available"`
	Contact                *Contact `json:"contact,omitempty"`
}

func (s State) idle() bool { return s.Phase == "" || s.Phase == "idle" || s.Phase == "ended" }

type Config struct {
	Instances map[string]Instance
	// Authorize verifies the portal session and the operator's access to the selected instance.
	Authorize func(*http.Request, string) (string, error)
	// Assign resolves the operator that the integrated application selects for the call.
	Assign func(context.Context, State) (Assignment, error)
	// AuthorizeDial verifies the operator can call this destination and returns any known contact.
	AuthorizeDial func(context.Context, DialRequest) (Contact, error)
	Logger        *slog.Logger
}

type Gateway struct {
	config Config
	lines  map[string]*line
}

type control struct {
	Action string `json:"action"`
	Number string `json:"number,omitempty"`
	CallID string `json:"callId,omitempty"`
	Record bool   `json:"record,omitempty"`
}

type operator struct {
	id      string
	socket  *websocket.Conn
	updates chan any
	audio   chan []byte
	last    State
}

type line struct {
	id       string
	instance Instance
	mu       sync.Mutex
	upstream *websocket.Conn
	clients  map[string]*operator
	state    State
	owner    string
	contact  *Contact
	pending  bool
	dialing  *Assignment
}

func New(config Config) (*Gateway, error) {
	if len(config.Instances) == 0 || config.Authorize == nil || config.Assign == nil || config.AuthorizeDial == nil {
		return nil, errors.New("call gateway requires instances, session authorization, routing and dialing authorization")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	g := &Gateway{config: config, lines: make(map[string]*line, len(config.Instances))}
	for id, instance := range config.Instances {
		if _, err := instance.endpoint("/call/pilot/ticket"); err != nil || id == "" || instance.APIKey == "" {
			return nil, fmt.Errorf("invalid call configuration for instance %q", id)
		}
		g.lines[id] = &line{id: id, instance: instance, clients: make(map[string]*operator)}
	}
	return g, nil
}

// Run holds one EvoGo control socket per instance even when no operator has the portal open.
func (g *Gateway) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for _, line := range g.lines {
		workers.Go(func() { g.runLine(ctx, line) })
	}
	workers.Wait()
}

// ServeHTTP upgrades an authenticated portal connection on the operator's origin.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	line := g.lines[r.URL.Query().Get("instanceId")]
	if line == nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	id, err := g.config.Authorize(r.WithContext(ctx), line.id)
	cancel()
	if err != nil || id == "" {
		http.Error(w, "Sem acesso ao discador desta instância.", http.StatusForbidden)
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: requestTimeout}
	socket, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer socket.Close()
	client := &operator{id: id, socket: socket, updates: make(chan any, 8), audio: make(chan []byte, 3)}
	line.mu.Lock()
	if line.clients[id] != nil {
		line.mu.Unlock()
		_ = socket.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "O discador já está aberto em outra aba."), time.Now().Add(requestTimeout))
		return
	}
	line.clients[id] = client
	line.publishLocked()
	line.mu.Unlock()
	defer line.remove(client)

	ctx, cancel = context.WithCancel(r.Context())
	defer cancel()
	go client.write(ctx)
	socket.SetReadLimit(4096)
	_ = socket.SetReadDeadline(time.Now().Add(socketTimeout))
	socket.SetPongHandler(func(string) error { return socket.SetReadDeadline(time.Now().Add(socketTimeout)) })
	for {
		kind, data, err := socket.ReadMessage()
		if err != nil {
			return
		}
		switch kind {
		case websocket.TextMessage:
			var command control
			if err := json.Unmarshal(data, &command); err != nil {
				client.problem("Comando de chamada inválido.")
				continue
			}
			g.command(ctx, line, client, command)
		case websocket.BinaryMessage:
			line.sendAudio(client, data)
		}
	}
}

func (g *Gateway) command(ctx context.Context, l *line, client *operator, command control) {
	var contact Contact
	if command.Action == "dial" {
		if !numberPattern.MatchString(command.Number) {
			client.problem("Digite o telefone completo com o código do país.")
			return
		}
		request := DialRequest{InstanceID: l.id, OperatorID: client.id, Number: command.Number}
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		var err error
		contact, err = g.config.AuthorizeDial(ctx, request)
		cancel()
		if err != nil {
			client.problem("Você não tem autorização para ligar para este contato.")
			return
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.upstream == nil || l.clients[client.id] != client {
		client.problem("A instância está indisponível para chamadas.")
		return
	}
	state := l.state
	if command.Action == "dial" {
		if !state.idle() || l.dialing != nil {
			client.problem("Já existe uma chamada nesta instância.")
			return
		}
	} else if l.owner != client.id || state.CallID == "" || state.CallID != command.CallID || l.pending || !canControl(state, command.Action) {
		client.problem("Esta chamada não está disponível para essa ação.")
		return
	}
	if err := l.sendLocked(websocket.TextMessage, command); err != nil {
		client.problem("Não foi possível enviar o comando ao Evolution GO.")
		return
	}
	if command.Action == "dial" {
		l.dialing = &Assignment{OperatorID: client.id, Contact: contact}
		l.publishLocked()
	} else {
		l.pending = true
	}
}

func canControl(state State, action string) bool {
	incomingOffer := state.Direction == "incoming" && state.Phase == "ringing"
	switch action {
	case "answer", "reject":
		return incomingOffer
	case "hangup":
		return !state.idle() && !incomingOffer
	default:
		return false
	}
}

func (l *line) sendAudio(client *operator, data []byte) {
	if len(data) != frameBytes {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.upstream != nil && l.clients[client.id] == client && l.owner == client.id && l.state.Phase == "active" {
		_ = l.sendLocked(websocket.BinaryMessage, data)
	}
}

func (l *line) sendLocked(kind int, message any) error {
	_ = l.upstream.SetWriteDeadline(time.Now().Add(requestTimeout))
	var err error
	if kind == websocket.BinaryMessage {
		err = l.upstream.WriteMessage(kind, message.([]byte))
	} else {
		err = l.upstream.WriteJSON(message)
	}
	if err != nil {
		_ = l.upstream.Close()
	}
	return err
}

func (l *line) publishLocked() {
	for id, client := range l.clients {
		state := State{Type: "state", InstanceID: l.id, Phase: "idle", SampleRate: 16000, FrameSamples: 960}
		if l.owner == id && l.state.CallID != "" {
			state = l.state
			state.Contact = l.contact
		}
		state.Ready = l.upstream != nil
		state.Available = state.Ready && l.state.idle() && l.dialing == nil
		if state != client.last {
			client.last = state
			client.notify(state)
		}
	}
}

func (l *line) remove(client *operator) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client.id)
	if l.upstream != nil && l.owner == client.id && canControl(l.state, "hangup") {
		_ = l.sendLocked(websocket.TextMessage, control{Action: "hangup", CallID: l.state.CallID})
	}
}

func (o *operator) notify(message any) {
	select {
	case o.updates <- message:
	default:
		_ = o.socket.Close()
	}
}

func (o *operator) problem(message string) {
	o.notify(map[string]string{"type": "error", "message": message})
}

func (o *operator) write(ctx context.Context) {
	defer o.socket.Close()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case update := <-o.updates:
			_ = o.socket.SetWriteDeadline(time.Now().Add(requestTimeout))
			err = o.socket.WriteJSON(update)
		case frame := <-o.audio:
			_ = o.socket.SetWriteDeadline(time.Now().Add(requestTimeout))
			err = o.socket.WriteMessage(websocket.BinaryMessage, frame)
		case <-ping.C:
			err = o.socket.WriteControl(websocket.PingMessage, nil, time.Now().Add(requestTimeout))
		}
		if err != nil {
			return
		}
	}
}
