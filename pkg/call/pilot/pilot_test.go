package pilot

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/purpshell/meowcaller"
	"go.mau.fi/whatsmeow/types"
)

type testCall struct {
	id     string
	phase  atomic.Int32
	mu     sync.Mutex
	source meowcaller.AudioSource
	sink   meowcaller.AudioSink
}

func newTestCall(id string, phase meowcaller.CallPhase) *testCall {
	call := &testCall{id: id}
	call.setPhase(phase)
	return call
}

func (f *testCall) ID() string                          { return f.id }
func (f *testCall) Peer() types.JID                     { return types.NewJID("15550100001", types.DefaultUserServer) }
func (f *testCall) State() meowcaller.CallPhase         { return meowcaller.CallPhase(f.phase.Load()) }
func (f *testCall) setPhase(phase meowcaller.CallPhase) { f.phase.Store(int32(phase)) }
func (f *testCall) Answer() error                       { f.setPhase(meowcaller.CallPhaseActive); return nil }
func (f *testCall) Reject() error                       { return f.Hangup() }

func (f *testCall) Hangup() error {
	f.setPhase(meowcaller.CallPhaseEnded)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.source != nil {
		_ = f.source.Close()
	}
	if f.sink != nil {
		_ = f.sink.Close()
	}
	return nil
}

func (f *testCall) Play(source meowcaller.AudioSource) *meowcaller.Player {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.source = source
	return nil
}

func (f *testCall) Receive(sink meowcaller.AudioSink) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sink = sink
}

func newTestPilot(t *testing.T, dial func(context.Context, string) (voiceCall, error)) (*Pilot, *binding, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	pilot := New("test-instance")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	session := &binding{
		ctx:    ctx,
		cancel: cancel,
		ready:  func() bool { return true },
		dial:   dial,
	}
	pilot.binding = session
	pilot.RegisterRoutes(router, func(ctx *gin.Context) {
		switch ctx.GetHeader("apikey") {
		case "pilot-fixture-key":
			ctx.Set("instance", &instance_model.Instance{Id: "test-instance"})
		case "other-fixture-key":
			ctx.Set("instance", &instance_model.Instance{Id: "other-instance"})
		default:
			ctx.AbortWithStatus(http.StatusUnauthorized)
		}
	})
	return pilot, session, router
}

func postTicket(t *testing.T, server, token string, wantStatus int) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server+"/call/pilot/ticket", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("apikey", token)
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != wantStatus {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("ticket status=%d, want %d (%s)", res.StatusCode, wantStatus, body)
	}
	if res.StatusCode != http.StatusOK {
		return ""
	}
	var ticket map[string]string
	if err := json.NewDecoder(res.Body).Decode(&ticket); err != nil || ticket["ticket"] == "" {
		t.Fatalf("missing ticket (%v)", err)
	}
	return ticket["ticket"]
}

func openConsole(t *testing.T, server, ticket string) *websocket.Conn {
	t.Helper()
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	ws, _, err := dialer.Dial("ws"+strings.TrimPrefix(server, "http")+"/call/pilot/socket", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close() })
	if err := ws.WriteJSON(map[string]string{"ticket": ticket}); err != nil {
		t.Fatal(err)
	}
	return ws
}

func waitState(t *testing.T, ws *websocket.Conn, want func(callState) bool) callState {
	t.Helper()
	_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind != websocket.TextMessage {
			continue
		}

		var state callState
		if err := json.Unmarshal(data, &state); err != nil || state.Type != "state" {
			t.Fatalf("expected state, received %s", data)
		}
		if want(state) {
			return state
		}
	}
}

func waitPhase(t *testing.T, ws *websocket.Conn, phase string) callState {
	t.Helper()
	return waitState(t, ws, func(state callState) bool { return state.Phase == phase })
}

func sendCommand(t *testing.T, ws *websocket.Conn, action command) {
	t.Helper()
	if err := ws.WriteJSON(action); err != nil {
		t.Fatal(err)
	}
}

func checkBidirectionalAudio(t *testing.T, ws *websocket.Conn, call *testCall) {
	t.Helper()
	call.mu.Lock()
	source, sink := call.source, call.sink
	call.mu.Unlock()
	if source == nil || sink == nil {
		t.Fatal("the call is missing its audio bridge")
	}

	remote := make([]float32, meowcaller.FrameSamples)
	remote[0], remote[1] = -.25, .75
	if err := sink.WriteFrame(remote); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		kind, encoded, err := ws.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if kind == websocket.BinaryMessage {
			if len(encoded) != frameBytes || int16(binary.LittleEndian.Uint16(encoded)) != -8192 ||
				int16(binary.LittleEndian.Uint16(encoded[2:])) != 24576 {
				t.Fatal("received WhatsApp audio differs from the synthetic frame")
			}
			break
		}
	}

	microphone := make([]byte, frameBytes)
	binary.LittleEndian.PutUint16(microphone, 16384)
	binary.LittleEndian.PutUint16(microphone[2:], 49152)
	if err := ws.WriteMessage(websocket.BinaryMessage, microphone); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		frame, err := source.ReadFrame()
		if err != nil {
			t.Fatal(err)
		}
		if len(frame) == meowcaller.FrameSamples && frame[0] == .5 && frame[1] == -.5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the call did not receive the browser's microphone frame")
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitState(t, ws, func(state callState) bool { return state.SentFrames == 1 && state.ReceivedFrames == 1 })
}

func TestPilotDialAndAnswerWithBidirectionalAudio(t *testing.T) {
	outgoing := newTestCall("outgoing-id", meowcaller.CallPhaseCalling)
	targets := make(chan string, 1)
	pilot, session, router := newTestPilot(t, func(_ context.Context, number string) (voiceCall, error) {
		targets <- number
		return outgoing, nil
	})
	server := httptest.NewServer(router)
	defer server.Close()
	ws := openConsole(t, server.URL, postTicket(t, server.URL, "pilot-fixture-key", http.StatusOK))
	defer ws.Close()

	initial := waitPhase(t, ws, "idle")
	if initial.SampleRate != 16000 || initial.FrameSamples != 960 {
		t.Fatalf("unexpected PCM format: %+v", initial)
	}
	sendCommand(t, ws, command{Action: "dial", Number: "+15550100001"})
	started := waitPhase(t, ws, "calling")
	if started.Direction != "outgoing" || started.CallID != outgoing.ID() || <-targets != "+15550100001" {
		t.Fatalf("wrong outgoing call: %+v", started)
	}
	outgoing.setPhase(meowcaller.CallPhaseActive)
	waitPhase(t, ws, "active")
	checkBidirectionalAudio(t, ws, outgoing)
	sendCommand(t, ws, command{Action: "hangup", CallID: outgoing.ID()})
	waitPhase(t, ws, "ended")

	incoming := newTestCall("incoming-id", meowcaller.CallPhaseRinging)
	pilot.offer(session, incoming)
	ringing := waitPhase(t, ws, "ringing")
	if ringing.Direction != "incoming" || ringing.CallID != incoming.ID() {
		t.Fatalf("wrong incoming call: %+v", ringing)
	}
	sendCommand(t, ws, command{Action: "answer", CallID: incoming.ID()})
	waitPhase(t, ws, "active")
	checkBidirectionalAudio(t, ws, incoming)

	// Ending this WhatsApp client generation must close its audio console.
	session.cancel()
	deadline := time.Now().Add(time.Second)
	for incoming.State() != meowcaller.CallPhaseEnded {
		if time.Now().After(deadline) {
			t.Fatal("the call remained open after the generation stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("the WebSocket remained open after the generation stopped")
	}
}

func TestPilotTicketsRequireInstanceAndExpire(t *testing.T) {
	pilot, session, router := newTestPilot(t, nil)
	server := httptest.NewServer(router)
	defer server.Close()

	postTicket(t, server.URL, "invalid", http.StatusUnauthorized)
	postTicket(t, server.URL, "other-fixture-key", http.StatusNotFound)
	expired := postTicket(t, server.URL, "pilot-fixture-key", http.StatusOK)
	pilot.mu.Lock()
	session.ticketUntil = time.Now().Add(-time.Second)
	pilot.mu.Unlock()
	ws := openConsole(t, server.URL, expired)
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := ws.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("expired ticket was not refused: %v", err)
	}

	ticket := postTicket(t, server.URL, "pilot-fixture-key", http.StatusOK)
	operator := openConsole(t, server.URL, ticket)
	defer operator.Close()
	waitPhase(t, operator, "idle")
	postTicket(t, server.URL, "pilot-fixture-key", http.StatusConflict)
	duplicate := openConsole(t, server.URL, ticket)
	defer duplicate.Close()
	_ = duplicate.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := duplicate.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("used ticket was not refused: %v", err)
	}
}

func TestPilotServesConsoleAndAssets(t *testing.T) {
	_, _, router := newTestPilot(t, nil)
	for path, expected := range map[string]string{
		"/call/pilot":               "Piloto de chamadas",
		"/call/pilot/ui/pilot.js":   "WebSocket",
		"/call/pilot/ui/capture.js": "registerProcessor",
		"/call/pilot/ui/pilot.css":  ":root",
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), expected) {
			t.Errorf("GET %s returned %d with Location %q", path, response.Code, response.Header().Get("Location"))
		}
	}
}

func TestDisabledPilotDoesNotRegisterOrAttach(t *testing.T) {
	pilot := New("")
	router := gin.New()
	pilot.RegisterRoutes(router, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/call/pilot", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("disabled route returned %d", response.Code)
	}
	if pilot.Attach("test-instance", nil) != nil || New("test-instance").Attach("other", nil) != nil {
		t.Fatal("pilot attached outside the configured test instance")
	}
}
