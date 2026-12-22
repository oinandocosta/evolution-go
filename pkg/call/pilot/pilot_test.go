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

	"github.com/evolution-foundation/evolution-go/pkg/call/recording"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/purpshell/meowcaller"
	"go.mau.fi/whatsmeow/types"
)

type testCall struct {
	id     string
	peer   types.JID
	phase  atomic.Int32
	mu     sync.Mutex
	source meowcaller.AudioSource
	sink   meowcaller.AudioSink
}

func newTestCall(id string, phase meowcaller.CallPhase) *testCall {
	call := &testCall{id: id, peer: types.NewJID("15550100001", types.DefaultUserServer)}
	call.setPhase(phase)
	return call
}

func (f *testCall) ID() string                          { return f.id }
func (f *testCall) Peer() types.JID                     { return f.peer }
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

func newTestPilot(t *testing.T, dial func(context.Context, string) (voiceCall, types.JID, error)) (*Pilot, *binding, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	pilot := New("test-instance")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	session := &binding{
		instanceID: "test-instance",
		ctx:        ctx,
		cancel:     cancel,
		ready:      func() bool { return true },
		dial:       dial,
	}
	pilot.bindings[session.instanceID] = session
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
	outgoing.peer = types.NewJID("112233445566779", types.HiddenUserServer)
	outgoingPhone := types.NewJID("15550100001", types.DefaultUserServer)
	targets := make(chan string, 1)
	pilot, session, router := newTestPilot(t, func(_ context.Context, number string) (voiceCall, types.JID, error) {
		targets <- number
		return outgoing, outgoingPhone, nil
	})
	if err := pilot.ConfigureRecordings(t.Context(), t.TempDir(), nil, ""); err != nil {
		t.Fatal(err)
	}
	incoming := newTestCall("incoming-id", meowcaller.CallPhaseRinging)
	incoming.peer = types.NewJID("112233445566778", types.HiddenUserServer)
	alternate := types.NewJID("15550100002", types.DefaultUserServer)
	session.contact = func(ctx context.Context, peer, alias types.JID) callContact {
		return lookupCallContact(ctx, testContactDevice(map[types.JID]types.ContactInfo{
			outgoingPhone: {FullName: "Contato discado"},
			alternate:     {FullName: "Contato de teste"},
		}, nil), peer, alias)
	}
	server := httptest.NewServer(router)
	defer server.Close()
	ws := openConsole(t, server.URL, postTicket(t, server.URL, "pilot-fixture-key", http.StatusOK))
	defer ws.Close()

	initial := waitPhase(t, ws, "idle")
	if initial.SampleRate != 16000 || initial.FrameSamples != 960 || !initial.RecordingAvailable {
		t.Fatalf("unexpected PCM format: %+v", initial)
	}
	sendCommand(t, ws, command{Action: "dial", Number: "+15550100001", Record: true})
	started := waitPhase(t, ws, "calling")
	if started.Direction != "outgoing" || started.CallID != outgoing.ID() || <-targets != "+15550100001" {
		t.Fatalf("wrong outgoing call: %+v", started)
	}
	if started.Number != "+15550100001" || started.ContactName != "Contato discado" || started.Peer != outgoing.peer.String() {
		t.Fatalf("wrong outgoing contact on dial: %+v", started)
	}
	outgoing.setPhase(meowcaller.CallPhaseActive)
	waitPhase(t, ws, "active")
	checkBidirectionalAudio(t, ws, outgoing)
	sendCommand(t, ws, command{Action: "hangup", CallID: outgoing.ID()})
	waitState(t, ws, func(state callState) bool { return state.Phase == "ended" && state.RecordingStatus == "ready" })
	audioPath := "/call/pilot/recordings/" + outgoing.ID() + "/audio"
	for token, status := range map[string]int{"": 401, "other-fixture-key": 404, "pilot-fixture-key": 200} {
		request := httptest.NewRequest(http.MethodGet, audioPath, nil)
		request.Header.Set("apikey", token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("wrong recording scope: got %d, want %d", response.Code, status)
		}
		if status == http.StatusOK {
			wav := response.Body.Bytes()
			if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Content-Type") != "audio/wav" ||
				len(wav) < 48 || string(wav[:4]) != "RIFF" || binary.LittleEndian.Uint16(wav[22:]) != 2 {
				t.Fatal("download did not return a private stereo WAV")
			}
			var operator, contact bool
			for offset := 44; offset+4 <= len(wav); offset += 4 {
				operator = operator || int16(binary.LittleEndian.Uint16(wav[offset:])) == 16384
				contact = contact || int16(binary.LittleEndian.Uint16(wav[offset+2:])) == -8192
			}
			if !operator || !contact {
				t.Fatal("the recording did not contain both synthetic voices")
			}
		}
	}

	pilot.offer(session, incomingOffer{call: incoming, alternate: alternate})
	ringing := waitPhase(t, ws, "ringing")
	if ringing.Direction != "incoming" || ringing.CallID != incoming.ID() {
		t.Fatalf("wrong incoming call: %+v", ringing)
	}
	if ringing.Number != "+15550100002" || ringing.ContactName != "Contato de teste" || ringing.Peer != incoming.peer.String() {
		t.Fatalf("wrong incoming contact on ring: %+v", ringing)
	}
	sendCommand(t, ws, command{Action: "answer", CallID: incoming.ID()})
	if active := waitPhase(t, ws, "active"); active.RecordingStatus != "" {
		t.Fatalf("a call without opt-in was captured: %+v", active)
	}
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

func TestRecordingKeepsMicrophoneWhenRelayQueueIsFull(t *testing.T) {
	store, err := recording.New(t.TempDir(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	capture, err := store.Begin("instance", "call")
	if err != nil {
		t.Fatal(err)
	}
	bridge := newAudioBridge(capture)
	for range cap(bridge.microphone) {
		bridge.fromBrowser(make([]byte, frameBytes))
	}
	overflow := make([]byte, frameBytes)
	binary.LittleEndian.PutUint16(overflow, 12345)
	bridge.fromBrowser(overflow)
	capture.Finish()
	deadline := time.Now().Add(2 * time.Second)
	for capture.Status() == recording.Saving && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	wav, info, err := store.Open("instance", "call")
	if err != nil {
		t.Fatal(err)
	}
	defer wav.Close()
	data, err := io.ReadAll(wav)
	if err != nil || info.Channels != 2 {
		t.Fatalf("expected a stereo recording: %+v (%v)", info, err)
	}
	for offset := 44; offset+4 <= len(data); offset += 4 {
		if binary.LittleEndian.Uint16(data[offset:]) == 12345 && binary.LittleEndian.Uint16(data[offset+2:]) == 0 {
			return
		}
	}
	t.Fatal("the left channel lost a frame received while the live relay queue was full")
}

func TestAudioConnectionTimeoutStartsAfterAnswer(t *testing.T) {
	started := time.Now()
	underlying := newTestCall("relay-without-audio", meowcaller.CallPhaseConnecting)
	outgoing := &outgoingCall{voiceCall: underlying}
	call := &consoleCall{call: outgoing, direction: "outgoing", startedAt: started}
	answerAt := started.Add(audioConnectionTimeout + time.Second)
	if call.audioConnectionExpired(answerAt) {
		t.Fatal("the audio timeout started before the peer answered")
	}
	outgoing.accepted.Store(true)
	if call.audioConnectionExpired(answerAt) || call.audioConnectionExpired(answerAt.Add(audioConnectionTimeout-time.Millisecond)) {
		t.Fatal("the audio timeout expired before its deadline")
	}
	if !call.audioConnectionExpired(answerAt.Add(audioConnectionTimeout)) {
		t.Fatal("the accepted call still has no media at the deadline")
	}
	underlying.setPhase(meowcaller.CallPhaseActive)
	if call.audioConnectionExpired(answerAt.Add(2 * audioConnectionTimeout)) {
		t.Fatal("the audio timeout would hang up an active call")
	}
}

func TestRemoteHangupEndsAnOutgoingCallThatIsStillConnecting(t *testing.T) {
	underlying := newTestCall("remote-hangup", meowcaller.CallPhaseConnecting)
	outgoing := &outgoingCall{voiceCall: underlying}
	outgoing.accepted.Store(true)
	_, _, router := newTestPilot(t, func(context.Context, string) (voiceCall, types.JID, error) {
		return outgoing, types.EmptyJID, nil
	})
	server := httptest.NewServer(router)
	defer server.Close()
	ws := openConsole(t, server.URL, postTicket(t, server.URL, "pilot-fixture-key", http.StatusOK))
	defer ws.Close()
	waitPhase(t, ws, "idle")
	sendCommand(t, ws, command{Action: "dial", Number: "+15550100001"})
	waitPhase(t, ws, "connecting")

	// Simulate the SDK's end callback followed by an already running media callback.
	outgoing.ended.Store(true)
	underlying.setPhase(meowcaller.CallPhaseActive)
	ended := waitPhase(t, ws, "ended")
	if ended.ConnectedAt != nil || ended.EndedAt == nil || ended.DurationSeconds != 0 {
		t.Fatalf("a call ended before audio still reported connected media: %+v", ended)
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

func TestPilotTwoInstancesKeepCallsAndAudioIndependent(t *testing.T) {
	firstCall := newTestCall("first-outgoing", meowcaller.CallPhaseCalling)
	secondCall := newTestCall("second-incoming", meowcaller.CallPhaseRinging)
	pilot := New(" first, second, first ")
	gin.SetMode(gin.TestMode)
	router := gin.New()
	pilot.RegisterRoutes(router, func(ctx *gin.Context) {
		ctx.Set("instance", &instance_model.Instance{Id: ctx.GetHeader("apikey")})
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	first := &binding{instanceID: "first", ctx: ctx, ready: func() bool { return true }, dial: func(context.Context, string) (voiceCall, types.JID, error) {
		return firstCall, types.EmptyJID, nil
	}}
	second := &binding{instanceID: "second", ctx: ctx, ready: func() bool { return true }}
	pilot.bindings["first"] = first
	pilot.bindings["second"] = second
	reports := make(chan CallReport, 2)
	pilot.SetCallReporter(func(report CallReport) { reports <- report })
	server := httptest.NewServer(router)
	defer server.Close()

	firstTicket := postTicket(t, server.URL, "first", http.StatusOK)
	secondTicket := postTicket(t, server.URL, "second", http.StatusOK)
	firstSocket := openConsole(t, server.URL, firstTicket)
	secondSocket := openConsole(t, server.URL, secondTicket)
	defer firstSocket.Close()
	defer secondSocket.Close()
	if waitPhase(t, firstSocket, "idle").InstanceID != "first" || waitPhase(t, secondSocket, "idle").InstanceID != "second" {
		t.Fatal("tickets did not bind their own instances")
	}
	postTicket(t, server.URL, "first", http.StatusConflict)
	postTicket(t, server.URL, "other", http.StatusNotFound)

	sendCommand(t, firstSocket, command{Action: "dial", Number: "+15550100001"})
	waitPhase(t, firstSocket, "calling")
	firstCall.setPhase(meowcaller.CallPhaseActive)
	waitPhase(t, firstSocket, "active")
	pilot.offer(second, incomingOffer{call: secondCall})
	waitPhase(t, secondSocket, "ringing")
	sendCommand(t, secondSocket, command{Action: "answer", CallID: secondCall.ID()})
	waitPhase(t, secondSocket, "active")
	checkBidirectionalAudio(t, firstSocket, firstCall)
	checkBidirectionalAudio(t, secondSocket, secondCall)

	sendCommand(t, firstSocket, command{Action: "hangup", CallID: secondCall.ID()})
	_ = firstSocket.SetReadDeadline(time.Now().Add(3 * time.Second))
	var problem map[string]string
	if err := firstSocket.ReadJSON(&problem); err != nil || problem["type"] != "error" {
		t.Fatalf("another instance's call must be rejected: %+v (%v)", problem, err)
	}
	sendCommand(t, firstSocket, command{Action: "hangup", CallID: firstCall.ID()})
	waitPhase(t, firstSocket, "ended")
	if secondCall.State() != meowcaller.CallPhaseActive {
		t.Fatal("ending the first call changed the second call")
	}
	sendCommand(t, secondSocket, command{Action: "hangup", CallID: secondCall.ID()})
	waitPhase(t, secondSocket, "ended")
	for _, id := range []string{"first", "second"} {
		select {
		case report := <-reports:
			if report.InstanceID != id || report.ConnectedAt.IsZero() || report.EndedAt.Before(report.ConnectedAt) {
				t.Fatalf("wrong report for %s: %+v", id, report)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing report for %s", id)
		}
	}
}

func TestPilotServesConsoleAndAssets(t *testing.T) {
	_, _, router := newTestPilot(t, nil)
	for path, expected := range map[string]string{
		"/call/pilot":                            "Piloto de chamadas",
		"/call/pilot/ui/pilot.js":                "openCallSocket",
		"/call/pilot/ui/client.mjs":              "new WebSocket",
		"/call/pilot/ui/call-controller.mjs":     "connectCallController",
		"/call/pilot/ui/browser-audio.mjs":       "AudioWorkletNode",
		"/call/pilot/ui/capture.js":              "registerProcessor",
		"/call/pilot/ui/pilot.css":               ":root",
		"/call/pilot/guides/api-call.md":         "Emitir o ticket no backend",
		"/call/pilot/guides/discador-externo.md": "authorize-dial",
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), expected) {
			t.Errorf("GET %s returned %d with Location %q", path, response.Code, response.Header().Get("Location"))
		}
	}
}

func TestPilotKeepsExplicitInstanceOptIn(t *testing.T) {
	instance := &instance_model.Instance{Id: "test-instance"}
	if New("").Enabled(instance) || New("other").Enabled(instance) || !New("test-instance").Enabled(instance) {
		t.Fatal("pilot enabled an unconfigured instance or ignored the existing allowlist")
	}
	instance.VoIPEnabled = true
	if !New("").Enabled(instance) {
		t.Fatal("a Manager-enabled instance still requires the environment allowlist")
	}
}
