package pilot

import (
	"encoding/json"
	"strings"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	waBinary "go.mau.fi/whatsmeow/binary"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// WhatsAppLogger connects the pilot's caller-side signaling to the wire nodes
// exposed by the current Whatsmeow logger.
func (p *Pilot) WhatsAppLogger(instance *instance_model.Instance, base waLog.Logger) waLog.Logger {
	if !p.Enabled(instance) {
		return base
	}
	return pilotWhatsAppLog{
		Logger: base,
		caller: &callerSignaling{
			logger: base.Sub("MeowCallerPilot"),
			send:   make(chan waBinary.Node, 8),
		},
	}
}

type pilotWhatsAppLog struct {
	waLog.Logger
	caller *callerSignaling
}

func (l pilotWhatsAppLog) Sub(module string) waLog.Logger {
	sub := l.Logger.Sub(module)
	switch module {
	case "Recv":
		return pilotNodeLog{sub, l.caller.observeAck}
	case "Send":
		return pilotNodeLog{sub, l.caller.observeSend}
	}
	return sub
}

type pilotNodeLog struct {
	waLog.Logger
	observe func(*waBinary.Node)
}

func (l pilotNodeLog) Debugf(format string, args ...any) {
	if format == "%s" && len(args) == 1 {
		if node, ok := args[0].(*waBinary.Node); ok && node != nil {
			l.observe(node)
		}
	}
	l.Logger.Debugf(format, args...)
}

// Only fixed milestones leave the SDK logger. Its event fields can contain phone
// identifiers and relay details.
type pilotCallLog struct{ waLog.Logger }

func (l pilotCallLog) Write(data []byte) (int, error) {
	var event struct {
		Message   string `json:"message"`
		Error     string `json:"error"`
		Connected int    `json:"connected"`
		Offered   int    `json:"offered"`
	}
	if json.Unmarshal(data, &event) != nil {
		return len(data), nil
	}

	switch event.Message {
	case "raw call adapter is unavailable":
		l.Warnf("Raw call adapter could not be installed")
	case "relay fanout established":
		l.Infof("Call media relays opened: connected=%d offered=%d", event.Connected, event.Offered)
	case "relay connect failed; continuing without it":
		l.Warnf("An offered call media relay could not be opened")
	case "call rejected by server", "offer sent; media starts when the relay endpoint arrives",
		"relay allocation arrived in call ack", "peer accepted outgoing call", "starting media",
		"call terminated", "peer rejected call", "rekeyed media to answering device", "failed to rekey media to answering device",
		"connecting media transport to relay", "relay DataChannel open", "sent STUN allocate",
		"relay silent after allocate, no bytes back yet (allocate undelivered or rejected)",
		"first RTP sent to relay, outbound media flowing",
		"first RTP-classified packet from relay, relay is bridging the peer's media",
		"first RTP decoded from relay, inbound audio flowing":
		l.Infof("%s", event.Message)
	case "media ended":
		switch {
		case strings.Contains(event.Error, "relay connect timed out"):
			l.Warnf("Media stopped: relay connection timed out")
		case strings.Contains(event.Error, "no relay reachable"):
			l.Warnf("Media stopped: no relay reachable")
		case strings.Contains(event.Error, "no usable endpoint"):
			l.Warnf("Media stopped: relay has no usable endpoint")
		case strings.Contains(event.Error, "relay token"):
			l.Warnf("Media stopped: relay token unavailable")
		case strings.Contains(event.Error, "context canceled"):
			l.Infof("Media closed")
		default:
			l.Warnf("Media stopped")
		}
	}
	return len(data), nil
}
