package pilot

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/purpshell/meowcaller"
	"github.com/purpshell/meowcaller/signaling"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestPilotDistinguishesInterimRejectionFromCallEnd(t *testing.T) {
	instance := &instance_model.Instance{Id: "test-instance"}
	client := whatsmeow.NewClient(&store.Device{}, waLog.Noop)
	pilot := New(instance.Id)
	t.Cleanup(pilot.Attach(instance, client))

	var delivered []any
	client.AddEventHandler(func(event any) { delivered = append(delivered, event) })
	meta := types.BasicCallMeta{CallID: "incoming-call"}
	interim := &events.CallReject{
		BasicCallMeta: meta,
		Data:          &waBinary.Node{Tag: "reject", Attrs: waBinary.Attrs{"reason": "enc"}},
	}
	end := &events.CallTerminate{BasicCallMeta: meta, Reason: "rejected_elsewhere"}
	decline := &events.CallReject{BasicCallMeta: types.BasicCallMeta{CallID: "declined-call"}}
	dispatch := client.DangerousInternals().DispatchEvent
	dispatch(interim)
	if len(delivered) != 0 {
		t.Fatal("interim signaling reached downstream call handlers")
	}
	dispatch(end)
	dispatch(decline)
	if len(delivered) != 2 || delivered[0] != end || delivered[1] != decline {
		t.Fatal("a definitive call end or decline did not reach downstream handlers")
	}
}

func TestOutgoingCallShowsRingingBeforePeerAnswersEvenWhenRelayStarts(t *testing.T) {
	const callID = "outgoing"
	peer := types.NewJID("456", types.HiddenUserServer)
	device := peer
	device.Device = 2
	signals := &callerSignaling{call: outgoingOffer{callID: callID, peer: peer}}
	fixture := newTestCall(callID, meowcaller.CallPhaseConnecting)
	call := &outgoingCall{voiceCall: fixture, ringing: signals.isRinging}

	signals.preAccept("other-call", device)
	signals.preAccept(callID, types.NewJID("789", types.HiddenUserServer))
	if phase := call.State(); phase != meowcaller.CallPhaseCalling {
		t.Fatalf("unexpected phase before the remote signal: %v", phase)
	}
	signals.preAccept(callID, device)
	if phase := call.State(); phase != meowcaller.CallPhaseRinging {
		t.Fatalf("unexpected phase after the peer received the call: %v", phase)
	}
	call.accepted.Store(true)
	if phase := call.State(); phase != meowcaller.CallPhaseConnecting {
		t.Fatalf("unexpected phase after the peer answered: %v", phase)
	}
	fixture.setPhase(meowcaller.CallPhaseActive)
	if phase := call.State(); phase != meowcaller.CallPhaseActive {
		t.Fatalf("unexpected phase with active audio: %v", phase)
	}
	fixture.setPhase(meowcaller.CallPhaseEnded)
	if phase := call.State(); phase != meowcaller.CallPhaseEnded {
		t.Fatalf("unexpected phase after hangup: %v", phase)
	}
}

func TestCallerSendsLatencyThenTransportForItsOwnOffer(t *testing.T) {
	const callID, offerID = "call-a", "offer-a"
	self := types.NewJID("123", types.HiddenUserServer)
	peer := types.NewJID("456", types.HiddenUserServer)
	answerer := peer
	answerer.Device = 2
	other := types.NewJID("789", types.HiddenUserServer)

	log := New("pilot").WhatsAppLogger(&instance_model.Instance{Id: "pilot"}, waLog.Noop).(pilotWhatsAppLog)
	caller := log.caller
	sent := make(chan waBinary.Node, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	id := 0
	go caller.run(ctx, func() string {
		id++
		return strconv.Itoa(id)
	}, func(_ context.Context, node waBinary.Node) error {
		sent <- node
		return nil
	})

	offer := waBinary.Node{
		Tag:   "call",
		Attrs: waBinary.Attrs{"id": offerID, "to": peer},
		Content: []waBinary.Node{{
			Tag:   "offer",
			Attrs: waBinary.Attrs{"call-id": callID, "call-creator": self},
		}},
	}
	log.Sub("Send").Debugf("%s", &offer)
	address := []byte{192, 0, 2, 5, 13, 150}
	ack := waBinary.Node{
		Tag:   "ack",
		Attrs: waBinary.Attrs{"class": "call", "type": "offer", "id": "unrelated-offer"},
		Content: []waBinary.Node{
			{
				Tag:   "relay",
				Attrs: waBinary.Attrs{"call-id": callID},
				Content: []waBinary.Node{
					{Tag: "te2", Attrs: waBinary.Attrs{"relay_name": "fna", "is_fna": "1"}, Content: []byte{192, 0, 2, 3, 13, 152}},
					{Tag: "te2", Attrs: waBinary.Attrs{"relay_name": "without-auth"}, Content: []byte{192, 0, 2, 4, 13, 150}},
					{Tag: "te2", Attrs: waBinary.Attrs{"relay_name": "selected", "auth_token_id": "1", "c2r_rtt": "28"}, Content: address},
				},
			},
			{Tag: "user", Content: []waBinary.Node{
				{Tag: "device", Attrs: waBinary.Attrs{"jid": answerer}},
				{Tag: "device", Attrs: waBinary.Attrs{"jid": other}},
			}},
		},
	}
	caller.accept(callID, other)
	caller.accept(callID, answerer)
	log.Sub("Recv").Debugf("%s", &ack)
	caller.mu.Lock()
	ackedWrongOffer := caller.call.acked
	caller.mu.Unlock()
	if ackedWrongOffer {
		t.Fatal("an unrelated ACK ended relay negotiation prematurely")
	}

	ack.Attrs["id"] = offerID
	log.Sub("Recv").Debugf("%s", &ack)
	log.Sub("Recv").Debugf("%s", &ack)
	caller.accept(callID, answerer)

	receive := func(tag, stanzaID string, to types.JID) waBinary.Node {
		t.Helper()
		select {
		case node := <-sent:
			attrs := node.AttrGetter()
			action := node.GetChildByTag(tag)
			actionAttrs := action.AttrGetter()
			if node.Tag != "call" || action.Tag != tag || attrs.OptionalString("id") != stanzaID ||
				attrs.OptionalJIDOrEmpty("to") != to || actionAttrs.OptionalString("call-id") != callID ||
				actionAttrs.OptionalJIDOrEmpty("call-creator") != self {
				t.Fatalf("unexpected %s stanza: %s", tag, &node)
			}
			return action
		case <-ctx.Done():
			t.Fatalf("did not send %s", tag)
			return waBinary.Node{}
		}
	}
	latency := receive("relaylatency", "1", peer)
	te := latency.GetChildByTag("te")
	teAttrs := te.AttrGetter()
	if teAttrs.OptionalString("relay_name") != "selected" || teAttrs.OptionalString("latency") != signaling.EncodeLatency(28) ||
		!bytes.Equal(te.Content.([]byte), address) {
		t.Fatalf("latency did not advertise the selected relay: %s", &te)
	}
	destinations := latency.GetChildByTag("destination")
	targets := destinations.GetChildrenByTag("to")
	if len(targets) != 1 || targets[0].AttrGetter().OptionalJIDOrEmpty("jid") != answerer {
		t.Fatalf("latency was not routed to the matching device: %s", &destinations)
	}
	transport := receive("transport", "2", answerer)
	attrs := transport.AttrGetter()
	if attrs.OptionalString("p2p-cand-round") != "1" || attrs.OptionalString("transport-message-type") != "1" {
		t.Fatalf("wrong transport candidate: %s", &transport)
	}
	if len(caller.send)+len(sent) != 0 {
		t.Fatal("duplicate offer acknowledgement or accept triggered another signal")
	}
}

func TestRelayLogReportsOnlyConnectionCounts(t *testing.T) {
	var output bytes.Buffer
	writer := pilotCallLog{relayLogRecorder{Logger: waLog.Noop, output: &output}}
	line := []byte(`{"message":"relay fanout established","connected":2,"offered":3,"relays":["relay-a","relay-b"],"call_id":"private-call"}`)
	_, _ = writer.Write(line)
	if got := output.String(); got != "Call media relays opened: connected=2 offered=3" {
		t.Fatalf("unexpected relay log: %q", got)
	}
}

type relayLogRecorder struct {
	waLog.Logger
	output *bytes.Buffer
}

func (r relayLogRecorder) Infof(format string, args ...any) {
	fmt.Fprintf(r.output, format, args...)
}
