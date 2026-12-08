package pilot

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/purpshell/meowcaller"
	"github.com/rs/zerolog"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

const ticketLifetime = 30 * time.Second

var (
	errOtherInstance = errors.New("O piloto está disponível apenas nas instâncias de teste configuradas.")
	errOffline       = errors.New("Conecte a instância de teste ao WhatsApp e tente novamente.")
	errConsoleInUse  = errors.New("Feche a outra aba de chamadas antes de conectar.")
	ErrUnpaired      = errors.New("Pareie o WhatsApp desta instância antes de ativar chamadas.")
)

// Pilot attaches calls to the existing WhatsApp clients of the opted-in instances.
type Pilot struct {
	allowed  map[string]struct{}
	mu       sync.Mutex
	bindings map[string]*binding
	report   func(CallReport)
}

type voiceCall interface {
	ID() string
	Peer() types.JID
	State() meowcaller.CallPhase
	Answer() error
	Reject() error
	Hangup() error
	Play(meowcaller.AudioSource) *meowcaller.Player
	Receive(meowcaller.AudioSink)
}

type outgoingCall struct {
	voiceCall
	ringing  func(string) bool
	accepted atomic.Bool
	ended    atomic.Bool
}

func (c *outgoingCall) State() meowcaller.CallPhase {
	phase := c.voiceCall.State()
	if c.ended.Load() || phase == meowcaller.CallPhaseEnded {
		c.ended.Store(true)
		return meowcaller.CallPhaseEnded
	}
	switch phase {
	case meowcaller.CallPhaseCalling, meowcaller.CallPhaseRinging, meowcaller.CallPhaseConnecting:
		// The SDK can begin preparing the relay before the other phone answers.
		if c.accepted.Load() {
			return meowcaller.CallPhaseConnecting
		}
		if phase == meowcaller.CallPhaseRinging || (c.ringing != nil && c.ringing(c.ID())) {
			return meowcaller.CallPhaseRinging
		}
		return meowcaller.CallPhaseCalling
	default:
		return phase
	}
}

// The pilot mutex guards the bindings, tickets and console slots. Each call is
// managed by its console's event loop.
type binding struct {
	instanceID  string
	ctx         context.Context
	cancel      context.CancelFunc
	ready       func() bool
	dial        func(context.Context, string) (voiceCall, error)
	peerNumber  func(context.Context, types.JID) string
	ticket      string
	ticketUntil time.Time
	console     *console
}

// New takes a comma-separated list of instance IDs. A single ID keeps the legacy behavior.
func New(instanceIDs string) *Pilot {
	allowed := make(map[string]struct{})
	for _, entry := range strings.Split(instanceIDs, ",") {
		if id := strings.TrimSpace(entry); id != "" {
			allowed[id] = struct{}{}
		}
	}
	return &Pilot{allowed: allowed, bindings: make(map[string]*binding)}
}

func (p *Pilot) Enabled(instance *instance_model.Instance) bool {
	if p == nil || instance == nil {
		return false
	}
	_, allowed := p.allowed[instance.Id]
	return allowed || instance.VoIPEnabled
}

func (p *Pilot) SetCallReporter(report func(CallReport)) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.report = report
}

// Attach must run before the WhatsApp receive loop starts. The returned
// cleanup closes the console for this client generation.
func (p *Pilot) Attach(instance *instance_model.Instance, wa *whatsmeow.Client) func() {
	if !p.Enabled(instance) || wa == nil {
		return nil
	}
	instanceID := instance.Id

	ctx, cancel := context.WithCancel(context.Background())
	callLogger := wa.Log.Sub("MeowCallerPilot")
	sdkLogger := zerolog.New(pilotCallLog{callLogger}).Level(zerolog.InfoLevel)
	caller := meowcaller.NewClient(wa, meowcaller.WithLogger(sdkLogger))
	detachSignaling := attachCallerSignaling(ctx, wa)
	var ringing func(string) bool
	if log, ok := wa.Log.(pilotWhatsAppLog); ok {
		ringing = log.caller.isRinging
	}
	session := &binding{
		instanceID: instanceID,
		ctx:        ctx,
		cancel:     cancel,
		ready:      func() bool { return wa.IsConnected() && wa.IsLoggedIn() },
		peerNumber: func(ctx context.Context, jid types.JID) string {
			if jid.Server == types.HiddenUserServer && wa.Store.LIDs != nil {
				if phone, err := wa.Store.LIDs.GetPNForLID(ctx, jid.ToNonAD()); err == nil {
					jid = phone
				}
			}
			if jid.Server == types.DefaultUserServer && phoneNumber.MatchString(jid.User) {
				return "+" + jid.User
			}
			return ""
		},
		dial: func(ctx context.Context, number string) (voiceCall, error) {
			target, err := resolveCallRecipient(ctx, number, wa.IsOnWhatsApp)
			if err != nil {
				callLogger.Warnf("Outgoing call recipient lookup did not resolve")
				return nil, err
			}
			call, err := caller.Call(ctx, target.String())
			if err != nil {
				callLogger.Warnf("Outgoing call offer failed")
				return nil, err
			}
			outgoing := &outgoingCall{voiceCall: call, ringing: ringing}
			call.OnPeerAccept(func() { outgoing.accepted.Store(true) })
			// Late media callbacks can arrive after the phone ends the call.
			call.OnEnd(func(string) { outgoing.ended.Store(true) })
			return outgoing, nil
		},
	}
	caller.OnIncomingCall(func(call *meowcaller.Call) {
		if _, group := call.GroupState(); group || call.IsVideo() {
			return
		}
		p.offer(session, call)
	})

	p.mu.Lock()
	previous := p.bindings[instanceID]
	p.bindings[instanceID] = session
	p.mu.Unlock()
	if previous != nil {
		previous.cancel()
	}

	return func() {
		cancel()
		detachSignaling()
		caller.OnIncomingCall(nil)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.bindings[instanceID] == session {
			delete(p.bindings, instanceID)
		}
	}
}

func (p *Pilot) offer(session *binding, call voiceCall) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bindings[session.instanceID] != session || session.console == nil || session.ctx.Err() != nil {
		return
	}
	// Keep the Whatsmeow event handler independent of the browser's speed.
	select {
	case session.console.offers <- call:
	default:
	}
}

func (p *Pilot) issueTicket(instance *instance_model.Instance) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.Enabled(instance) {
		return "", errOtherInstance
	}
	session := p.bindings[instance.Id]
	if session == nil || session.ctx.Err() != nil || !session.ready() {
		return "", errOffline
	}
	if session.console != nil {
		return "", errConsoleInUse
	}
	session.ticket = rand.Text()
	session.ticketUntil = time.Now().Add(ticketLifetime)
	return session.ticket, nil
}

func (p *Pilot) claim(ticket string) (*binding, *console) {
	if ticket == "" {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for _, session := range p.bindings {
		if session.ticket == "" || !now.Before(session.ticketUntil) || session.console != nil ||
			subtle.ConstantTimeCompare([]byte(session.ticket), []byte(ticket)) != 1 ||
			session.ctx.Err() != nil || !session.ready() {
			continue
		}
		session.ticket = ""
		operator := &console{
			ctx:        session.ctx,
			instanceID: session.instanceID,
			dial:       session.dial,
			peerNumber: session.peerNumber,
			offers:     make(chan voiceCall, 1),
			report:     p.report,
		}
		session.console = operator
		return session, operator
	}
	return nil, nil
}
