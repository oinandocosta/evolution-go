package pilot

import (
	"bytes"
	"context"
	"strconv"
	"testing"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/purpshell/meowcaller"
	"github.com/purpshell/meowcaller/signaling"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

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

func TestCallerRepliesToRelayProbesUsingTheAllocatedRelay(t *testing.T) {
	const callID = "outbound-audio"
	self := types.NewJID("123", types.HiddenUserServer)
	peer := types.NewJID("456", types.HiddenUserServer)
	device := peer
	device.Device = 2
	caller := &callerSignaling{
		logger: waLog.Noop,
		send:   make(chan waBinary.Node, 4),
		call:   outgoingOffer{stanzaID: "offer", callID: callID, peer: peer, creator: self},
	}
	selected := []byte{192, 0, 2, 3, 13, 150}
	other := []byte{192, 0, 2, 4, 13, 150}
	probe := &events.CallRelayLatency{
		BasicCallMeta: types.BasicCallMeta{From: device, CallCreator: self, CallID: callID},
		Data: &waBinary.Node{Tag: "relaylatency", Content: []waBinary.Node{
			{Tag: "te", Attrs: waBinary.Attrs{"relay_name": "allocated"}, Content: selected},
			{Tag: "te", Attrs: waBinary.Attrs{"relay_name": "unused"}, Content: other},
		}},
	}
	caller.observeRelayLatency(probe)
	if len(caller.send) != 0 {
		t.Fatal("answered a remote probe before selecting a relay")
	}
	caller.observeAck(&waBinary.Node{
		Tag: "ack", Attrs: waBinary.Attrs{"id": "offer", "class": "call"},
		Content: []waBinary.Node{{Tag: "relay", Attrs: waBinary.Attrs{"call-id": callID}, Content: []waBinary.Node{
			{Tag: "te2", Attrs: waBinary.Attrs{"relay_name": "allocated", "c2r_rtt": "37"}, Content: string(selected)},
		}}},
	})
	if len(caller.send) != 3 {
		t.Fatalf("expected the offer advertisement and two probe replies, got %d", len(caller.send))
	}
	first := <-caller.send
	firstRelay := first.GetChildByTag("relaylatency", "te")
	if first.AttrGetter().OptionalJIDOrEmpty("to") != peer ||
		firstRelay.AttrGetter().OptionalString("latency") != signaling.EncodeLatency(37) {
		t.Fatal("the initial relay advertisement must still use the ACK's RTT")
	}
	replies := map[string]string{}
	for len(caller.send) != 0 {
		reply := <-caller.send
		latency := reply.GetChildByTag("relaylatency")
		if reply.AttrGetter().OptionalJIDOrEmpty("to") != device || latency.AttrGetter().OptionalString("call-id") != callID {
			t.Fatal("the probe reply did not go to the matching caller device and call")
		}
		candidate := latency.GetChildByTag("te")
		attrs := candidate.AttrGetter()
		replies[attrs.OptionalString("relay_name")] = attrs.OptionalString("latency")
	}
	if replies["allocated"] != signaling.EncodeLatency(selectedRelayLatency) || replies["unused"] != signaling.EncodeLatency(unusedRelayLatency) {
		t.Fatalf("the probe replies did not prefer the existing media route: %v", replies)
	}
	caller.observeRelayLatency(probe)
	probe.CallID = "stale-call"
	caller.observeRelayLatency(probe)
	if len(caller.send) != 0 {
		t.Fatal("duplicate or stale probes triggered a new signal")
	}
	probe.CallID = callID
	probe.From.Device = 3
	probe.From.User = "999"
	caller.observeRelayLatency(probe)
	if len(caller.send) != 0 {
		t.Fatal("a different account affected the session's relay")
	}
}
