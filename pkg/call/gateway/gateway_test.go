package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type packet struct {
	kind int
	data []byte
}

type fixture struct {
	address string
	sockets chan *websocket.Conn
	frames  chan packet
}

func evoGoFixture(t *testing.T, instanceID string) *fixture {
	t.Helper()
	f := &fixture{sockets: make(chan *websocket.Conn, 1), frames: make(chan packet, 16)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /call/pilot/ticket", func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("apikey") != "test-key-"+instanceID {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"ticket": "test-ticket"})
	})
	mux.HandleFunc("GET /call/pilot/socket", func(w http.ResponseWriter, req *http.Request) {
		upgrader := websocket.Upgrader{}
		socket, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer socket.Close()
		var auth map[string]string
		if socket.ReadJSON(&auth) != nil || auth["ticket"] != "test-ticket" {
			return
		}
		if socket.WriteJSON(State{Type: "state", InstanceID: instanceID, Phase: "idle", SampleRate: 16000, FrameSamples: 960}) != nil {
			return
		}
		f.sockets <- socket
		for {
			kind, data, err := socket.ReadMessage()
			if err != nil {
				return
			}
			select {
			case f.frames <- packet{kind: kind, data: data}:
			case <-t.Context().Done():
				return
			}
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	f.address = server.URL
	return f
}

func take[T any](t *testing.T, queue <-chan T) T {
	t.Helper()
	select {
	case result := <-queue:
		return result
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for the gateway")
		var empty T
		return empty
	}
}

func sendJSON(t *testing.T, socket *websocket.Conn, value any) {
	t.Helper()
	if err := socket.WriteJSON(value); err != nil {
		t.Fatal(err)
	}
}

func sentCommand(t *testing.T, f *fixture, expected control) {
	t.Helper()
	frame := take(t, f.frames)
	var command control
	if frame.kind != websocket.TextMessage || json.Unmarshal(frame.data, &command) != nil || command != expected {
		t.Fatalf("upstream command=%s, expected %+v", frame.data, expected)
	}
}

func openOperator(t *testing.T, url, instance, id string) (*websocket.Conn, int) {
	t.Helper()
	header := make(http.Header)
	header.Set("Cookie", "operator="+id)
	socket, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+"/?instanceId="+instance, header)
	if err != nil {
		if res != nil {
			_ = res.Body.Close()
			return nil, res.StatusCode
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	return socket, res.StatusCode
}

func waitEvent(t *testing.T, ws *websocket.Conn, accept func(State) bool) State {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var state State
		if kind == websocket.TextMessage && json.Unmarshal(data, &state) == nil && accept(state) {
			return state
		}
	}
}

func waitPhase(t *testing.T, ws *websocket.Conn, phase string) State {
	t.Helper()
	return waitEvent(t, ws, func(event State) bool { return event.Type == "state" && event.Phase == phase && event.Ready })
}

func expectErrorWithoutContact(t *testing.T, ws *websocket.Conn) {
	t.Helper()
	waitEvent(t, ws, func(event State) bool {
		if event.CallID != "" || event.Contact != nil || event.Peer != "" || event.Number != "" {
			t.Fatal("an unassigned operator received call details")
		}
		return event.Type == "error"
	})
}

func TestRoutesIncomingCallToResponsibleOperatorAndIsolatesAudio(t *testing.T) {
	first, second := evoGoFixture(t, "one"), evoGoFixture(t, "two")
	lookups := make(chan State, 4)
	router, err := New(Config{
		Instances: map[string]Instance{
			"one": {URL: first.address, APIKey: "test-key-one"},
			"two": {URL: second.address, APIKey: "test-key-two"},
		},
		Authorize: func(req *http.Request, instance string) (string, error) {
			cookie, err := req.Cookie("operator")
			if err != nil || (cookie.Value != "ana" && cookie.Value != "bia") || (instance == "two" && cookie.Value != "bia") {
				return "", errors.New("no instance access")
			}
			return cookie.Value, nil
		},
		Assign: func(_ context.Context, state State) (Assignment, error) {
			lookups <- state
			return Assignment{OperatorID: "ana", Contact: Contact{Name: "Cliente de teste", ReferenceID: "123"}}, nil
		},
		AuthorizeDial: func(_ context.Context, request DialRequest) (Contact, error) {
			if request.OperatorID != "bia" || request.Number != "+15550100002" {
				return Contact{}, errors.New("no contact access")
			}
			return Contact{Name: "Contato de saída", ReferenceID: "456"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { router.Run(ctx); close(done) }()
	t.Cleanup(func() { take(t, done) })
	portal := httptest.NewServer(router)
	t.Cleanup(portal.Close)
	upstream, otherUpstream := take(t, first.sockets), take(t, second.sockets)
	if _, status := openOperator(t, portal.URL, "one", "anonymous"); status != http.StatusForbidden {
		t.Fatalf("unauthenticated upgrade status=%d", status)
	}
	if _, status := openOperator(t, portal.URL, "two", "ana"); status != http.StatusForbidden {
		t.Fatalf("cross-instance upgrade status=%d", status)
	}

	incoming := State{Type: "state", InstanceID: "one", Phase: "ringing", Direction: "incoming", CallID: "incoming-1", Peer: "111@lid", Number: "+15550100001", SampleRate: 16000, FrameSamples: 960}
	sendJSON(t, upstream, incoming)
	if lookup := take(t, lookups); lookup.CallID != incoming.CallID || lookup.Number != incoming.Number {
		t.Fatalf("unexpected assignment request: %+v", lookup)
	}
	bia, _ := openOperator(t, portal.URL, "one", "bia")
	if state := waitPhase(t, bia, "idle"); state.Available || state.CallID != "" || state.Contact != nil {
		t.Fatalf("unexpected state for a non-owner: %+v", state)
	}
	sendJSON(t, bia, control{Action: "answer", CallID: incoming.CallID})
	expectErrorWithoutContact(t, bia)
	ana, _ := openOperator(t, portal.URL, "one", "ana")
	if offer := waitPhase(t, ana, "ringing"); offer.CallID != incoming.CallID || offer.Contact == nil || offer.Contact.ReferenceID != "123" {
		t.Fatalf("the responsible operator did not receive the call: %+v", offer)
	}
	sendJSON(t, ana, control{Action: "answer", CallID: incoming.CallID})
	sentCommand(t, first, control{Action: "answer", CallID: incoming.CallID})
	incoming.Phase = "active"
	incoming.ConnectedAt = time.Now().UTC().Format(time.RFC3339)
	sendJSON(t, upstream, incoming)
	waitPhase(t, ana, "active")

	biaOther, _ := openOperator(t, portal.URL, "two", "bia")
	if !waitPhase(t, biaOther, "idle").Available {
		t.Fatal("the other instance should remain free")
	}
	sendJSON(t, biaOther, control{Action: "dial", Number: "+15550100002"})
	sentCommand(t, second, control{Action: "dial", Number: "+15550100002"})
	outgoing := State{Type: "state", InstanceID: "two", Phase: "active", Direction: "outgoing", CallID: "outgoing-2", Number: "+15550100002", SampleRate: 16000, FrameSamples: 960}
	sendJSON(t, otherUpstream, outgoing)
	if state := waitPhase(t, biaOther, "active"); state.Contact == nil || state.Contact.ReferenceID != "456" {
		t.Fatalf("missing outbound contact: %+v", state)
	}

	for _, pair := range []struct {
		browser, server *websocket.Conn
		input           *fixture
		wave            byte
	}{{ana, upstream, first, 17}, {biaOther, otherUpstream, second, 29}} {
		browserFrame := bytes.Repeat([]byte{pair.wave}, frameBytes)
		if err := pair.browser.WriteMessage(websocket.BinaryMessage, browserFrame); err != nil {
			t.Fatal(err)
		}
		if frame := take(t, pair.input.frames); frame.kind != websocket.BinaryMessage || !bytes.Equal(frame.data, browserFrame) {
			t.Fatal("the microphone frame was not isolated to its call")
		}
		remoteFrame := bytes.Repeat([]byte{pair.wave + 1}, frameBytes)
		if err := pair.server.WriteMessage(websocket.BinaryMessage, remoteFrame); err != nil {
			t.Fatal(err)
		}
		_ = pair.browser.SetReadDeadline(time.Now().Add(4 * time.Second))
		kind, data, err := pair.browser.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || !bytes.Equal(data, remoteFrame) {
			t.Fatal("the receiver did not get the PCM for its call")
		}
	}
	sendJSON(t, bia, control{Action: "hangup", CallID: incoming.CallID})
	expectErrorWithoutContact(t, bia)
	sendJSON(t, ana, control{Action: "hangup", CallID: incoming.CallID})
	sentCommand(t, first, control{Action: "hangup", CallID: incoming.CallID})
	incoming.Phase, incoming.DurationSeconds = "ended", 12
	sendJSON(t, upstream, incoming)
	if ended := waitPhase(t, ana, "ended"); ended.DurationSeconds != 12 || !ended.Available {
		t.Fatalf("unexpected final state: %+v", ended)
	}
	if response := waitPhase(t, bia, "idle"); response.CallID != "" || response.Contact != nil {
		t.Fatal("the finished call was visible to the wrong operator")
	}

	incoming.CallID, incoming.Phase = "incoming-2", "ringing"
	sendJSON(t, upstream, incoming)
	waitPhase(t, ana, "ringing")
	sendJSON(t, ana, control{Action: "reject", CallID: incoming.CallID})
	sentCommand(t, first, control{Action: "reject", CallID: incoming.CallID})
}
