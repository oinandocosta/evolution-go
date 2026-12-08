package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
)

func (i Instance) endpoint(path string) (*url.URL, error) {
	base, err := url.Parse(i.URL)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("expected an HTTP(S) Evolution GO URL")
	}
	return base.JoinPath(path), nil
}

func (i Instance) connect(ctx context.Context) (*websocket.Conn, error) {
	endpoint, err := i.endpoint("/call/pilot/ticket")
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("apikey", i.APIKey)
	client := &http.Client{
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Evolution GO ticket returned HTTP %d", response.StatusCode)
	}
	var auth struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&auth); err != nil || auth.Ticket == "" {
		return nil, errors.New("Evolution GO did not return a ticket")
	}
	endpoint, _ = i.endpoint("/call/pilot/socket")
	if endpoint.Scheme == "https" {
		endpoint.Scheme = "wss"
	} else {
		endpoint.Scheme = "ws"
	}
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = requestTimeout
	socket, failure, err := dialer.DialContext(ctx, endpoint.String(), nil)
	if err != nil {
		if failure != nil {
			_ = failure.Body.Close()
		}
		return nil, err
	}
	_ = socket.SetWriteDeadline(time.Now().Add(requestTimeout))
	if err := socket.WriteJSON(auth); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

func (g *Gateway) runLine(ctx context.Context, l *line) {
	for ctx.Err() == nil {
		if err := g.runSession(ctx, l); err != nil && ctx.Err() == nil {
			g.config.Logger.Warn("Evolution GO call session unavailable", "instance", l.id, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (g *Gateway) runSession(ctx context.Context, l *line) error {
	socket, err := l.instance.connect(ctx)
	if err != nil {
		return err
	}
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	socket.SetReadLimit(8192)
	_ = socket.SetReadDeadline(time.Now().Add(requestTimeout))
	var initial State
	if err := socket.ReadJSON(&initial); err != nil {
		return err
	}
	if initial.Type != "state" || initial.InstanceID != l.id {
		return errors.New("Evolution GO ticket belongs to a different instance")
	}

	l.mu.Lock()
	l.upstream = socket
	l.state = initial
	l.owner, l.contact = "", nil
	l.publishLocked()
	l.mu.Unlock()
	defer l.disconnected()
	handlePing := socket.PingHandler()
	socket.SetPingHandler(func(data string) error {
		_ = socket.SetReadDeadline(time.Now().Add(socketTimeout))
		return handlePing(data)
	})
	for {
		_ = socket.SetReadDeadline(time.Now().Add(socketTimeout))
		kind, data, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind == websocket.BinaryMessage {
			l.receiveAudio(data)
			continue
		}
		var event struct {
			State
			Message string `json:"message"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		switch event.Type {
		case "state":
			if event.InstanceID != l.id {
				return errors.New("Evolution GO sent state for a different instance")
			}
			g.receiveState(ctx, l, event.State)
		case "error":
			l.receiveError(event.Message)
		}
	}
}

func (g *Gateway) receiveState(ctx context.Context, l *line, state State) {
	l.mu.Lock()
	defer l.mu.Unlock()
	newCall := state.CallID != l.state.CallID
	if newCall || state.Phase != l.state.Phase {
		l.pending = false
	}
	if newCall {
		l.owner, l.contact = "", nil
		if state.Direction == "outgoing" && l.dialing != nil {
			l.owner, l.contact = l.dialing.OperatorID, &l.dialing.Contact
			l.dialing = nil
		}
		if state.Direction == "incoming" && state.Phase == "ringing" {
			go g.assign(ctx, l, l.upstream, state)
		}
	}
	l.state = state
	if l.owner != "" && l.clients[l.owner] == nil && !l.pending && canControl(state, "hangup") {
		l.pending = l.sendLocked(websocket.TextMessage, control{Action: "hangup", CallID: state.CallID}) == nil
	}
	l.publishLocked()
}

func (g *Gateway) assign(ctx context.Context, l *line, socket *websocket.Conn, state State) {
	lookup, cancel := context.WithTimeout(ctx, requestTimeout)
	assignment, err := g.config.Assign(lookup, state)
	cancel()
	if err != nil {
		g.config.Logger.Warn("Could not assign the incoming call", "instance", l.id)
		return
	}
	if assignment.OperatorID == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.upstream == socket && l.state.CallID == state.CallID && l.state.Phase == "ringing" {
		l.owner, l.contact = assignment.OperatorID, &assignment.Contact
		l.publishLocked()
	}
}

func (l *line) receiveError(message string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending = false
	owner := l.owner
	if l.dialing != nil {
		owner = l.dialing.OperatorID
		l.dialing = nil
	}
	if client := l.clients[owner]; client != nil {
		client.problem(message)
	}
	l.publishLocked()
}

func (l *line) receiveAudio(data []byte) {
	if len(data) != frameBytes {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if client := l.clients[l.owner]; client != nil && l.state.Phase == "active" {
		select {
		case client.audio <- data:
		default:
		}
	}
}

func (l *line) disconnected() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.upstream, l.dialing = nil, nil
	l.pending = false
	if !l.state.idle() {
		l.state.Phase = "ended"
		l.state.EndedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if client := l.clients[l.owner]; client != nil {
			client.problem("A conexão com a instância caiu e a chamada foi encerrada.")
		}
	}
	l.publishLocked()
}
