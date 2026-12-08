package pilot

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/purpshell/meowcaller/signaling"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// callerSignaling completes the relay negotiation for 1:1 calls that this
// pilot starts. The MeowCaller engine still manages the call and the audio.
// https://github.com/oxidezap/whatsapp-rust/pull/1794
type callerSignaling struct {
	logger waLog.Logger
	send   chan waBinary.Node

	mu   sync.Mutex
	call outgoingOffer
}

type outgoingOffer struct {
	stanzaID string
	callID   string
	creator  types.JID
	peer     types.JID
	answerer types.JID
	acked    bool
	ringing  bool
	signals  map[string]string
}

func attachCallerSignaling(ctx context.Context, wa *whatsmeow.Client) func() {
	log, ok := wa.Log.(pilotWhatsAppLog)
	if !ok {
		return func() {}
	}
	caller := log.caller
	handler := wa.AddEventHandler(func(event any) {
		switch event := event.(type) {
		case *events.CallPreAccept:
			caller.preAccept(event.CallID, event.From)
		case *events.CallAccept:
			caller.accept(event.CallID, event.From)
		case *events.CallTerminate:
			caller.end(event.CallID)
		case *events.CallReject:
			caller.end(event.CallID)
		}
	})
	go caller.run(ctx, wa.GenerateMessageID, wa.DangerousInternals().SendNode)
	return func() { wa.RemoveEventHandler(handler) }
}

func (s *callerSignaling) preAccept(callID string, peer types.JID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if callID != "" && s.call.callID == callID && s.call.peer.ToNonAD() == peer.ToNonAD() {
		s.call.ringing = true
	}
}

func (s *callerSignaling) isRinging(callID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.call.callID == callID && s.call.ringing
}

func (s *callerSignaling) observeSend(node *waBinary.Node) {
	if node.Tag != "call" || len(node.GetChildren()) != 1 {
		return
	}
	action := node.GetChildren()[0]
	attrs := action.AttrGetter()
	callID := attrs.OptionalString("call-id")
	if callID == "" {
		return
	}
	switch action.Tag {
	case "offer":
		wrapper := node.AttrGetter()
		stanzaID := wrapper.OptionalString("id")
		peer := wrapper.OptionalJIDOrEmpty("to")
		creator := attrs.OptionalJIDOrEmpty("call-creator")
		if stanzaID == "" || creator.IsEmpty() || peer.Server != types.HiddenUserServer ||
			!attrs.OptionalJIDOrEmpty("group-jid").IsEmpty() {
			return
		}
		s.mu.Lock()
		s.call = outgoingOffer{stanzaID: stanzaID, callID: callID, creator: creator, peer: peer}
		s.mu.Unlock()
	case "terminate":
		s.end(callID)
	}
}

func (s *callerSignaling) observeAck(node *waBinary.Node) {
	if node.Tag != "ack" || node.AttrGetter().OptionalString("class") != "call" {
		return
	}
	attrs := node.AttrGetter()
	s.mu.Lock()
	defer s.mu.Unlock()
	call := &s.call
	stanzaID := attrs.OptionalString("id")
	rejected := attrs.OptionalString("error") != ""
	if action, ok := call.signals[stanzaID]; ok {
		delete(call.signals, stanzaID)
		if rejected {
			s.logger.Warnf("WhatsApp rejected outbound %s signaling", action)
		} else {
			s.logger.Infof("WhatsApp acknowledged outbound %s signaling", action)
		}
		return
	}
	if call.stanzaID == "" || stanzaID != call.stanzaID || call.acked {
		return
	}
	relay, found := node.GetOptionalChildByTag("relay")
	if !found {
		relay, found = node.GetOptionalChildByTag("offer", "relay")
	}
	matches := found && relay.AttrGetter().OptionalString("call-id") == call.callID
	s.logger.Infof("MeowCaller pilot offer ack: relay=%t relay_call_id=%t rejected=%t", found, matches, rejected)
	if rejected || !matches {
		return
	}
	call.acked = true
	if endpoint, address := callerRelayEndpoint(relay); len(address) != 0 {
		ep := endpoint.AttrGetter()
		rtt, err := strconv.ParseUint(ep.OptionalString("c2r_rtt"), 10, 24)
		if err != nil {
			rtt = 40
		}
		s.enqueue(signaling.BuildRelayLatency(&signaling.RelayLatencyParams{
			CallID:       call.callID,
			To:           call.peer,
			CallCreator:  call.creator,
			LatencyMs:    uint32(rtt),
			RelayName:    ep.OptionalString("relay_name"),
			AddressBytes: bytes.Clone(address),
			Devices:      offerAckDevices(node, call.peer),
		}))
	}
	if !call.answerer.IsEmpty() {
		s.enqueueTransport(*call)
	}
}

func (s *callerSignaling) accept(callID string, answerer types.JID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	call := &s.call
	if callID == "" || call.callID != callID || answerer.ToNonAD() != call.peer.ToNonAD() || !call.answerer.IsEmpty() {
		return
	}
	call.answerer = answerer
	if call.acked {
		s.enqueueTransport(*call)
	}
}

func (s *callerSignaling) end(callID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.call.callID == callID {
		s.call = outgoingOffer{}
	}
}

func (s *callerSignaling) enqueueTransport(call outgoingOffer) {
	round, relayCandidate := "1", "1"
	s.enqueue(signaling.BuildTransport(&signaling.TransportParams{
		CallID:               call.callID,
		To:                   call.answerer,
		CallCreator:          call.creator,
		P2PCandRound:         &round,
		TransportMessageType: &relayCandidate,
	}))
}

func (s *callerSignaling) enqueue(node waBinary.Node) bool {
	select {
	case s.send <- node:
		return true
	default:
		s.logger.Warnf("Outbound call signaling queue is full")
		return false
	}
}

func (s *callerSignaling) run(ctx context.Context, nextID func() string, sendNode func(context.Context, waBinary.Node) error) {
	for {
		select {
		case <-ctx.Done():
			return
		case node := <-s.send:
			action := node.GetChildren()[0]
			callID := action.AttrGetter().OptionalString("call-id")
			if ctx.Err() != nil {
				return
			}
			s.mu.Lock()
			if callID != s.call.callID {
				s.mu.Unlock()
				continue
			}
			stanzaID := nextID()
			if s.call.signals == nil {
				s.call.signals = make(map[string]string)
			}
			s.call.signals[stanzaID] = action.Tag
			s.mu.Unlock()
			node.Attrs["id"] = stanzaID
			sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := sendNode(sendCtx, node)
			cancel()
			if err != nil {
				s.mu.Lock()
				delete(s.call.signals, stanzaID)
				s.mu.Unlock()
				s.logger.Warnf("Outbound %s could not be sent", action.Tag)
			} else {
				s.logger.Infof("Outbound %s sent", action.Tag)
			}
		}
	}
}

func relayAddressBytes(node waBinary.Node) []byte {
	switch data := node.Content.(type) {
	case []byte:
		return data
	case string:
		return []byte(data)
	default:
		return nil
	}
}

// Announce the first endpoint in MeowCaller's outbound order. The engine can
// carry media on the other offered endpoints if the phone selects one of them.
func callerRelayEndpoint(relay waBinary.Node) (waBinary.Node, []byte) {
	var preferred waBinary.Node
	var address []byte
	best := -1
	for _, endpoint := range relay.GetChildrenByTag("te2") {
		data := relayAddressBytes(endpoint)
		if len(data) != 6 {
			continue
		}
		attrs := endpoint.AttrGetter()
		rank := 0
		if attrs.OptionalString("is_fna") != "1" {
			rank = 1
			if token, _ := strconv.ParseUint(attrs.OptionalString("auth_token_id"), 10, 32); token != 0 {
				return endpoint, data
			}
		}
		if rank > best {
			preferred, address, best = endpoint, data, rank
		}
	}
	return preferred, address
}

func offerAckDevices(ack *waBinary.Node, peer types.JID) []types.JID {
	var devices []types.JID
	var walk func(waBinary.Node)
	walk = func(node waBinary.Node) {
		switch node.Tag {
		case "relay":
			return
		case "device":
			device := node.AttrGetter().OptionalJIDOrEmpty("jid")
			if device.ToNonAD() == peer.ToNonAD() && !slices.Contains(devices, device) {
				devices = append(devices, device)
			}
		default:
			for _, child := range node.GetChildren() {
				walk(child)
			}
		}
	}
	walk(*ack)
	return devices
}
