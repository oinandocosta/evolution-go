package pilot

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/purpshell/meowcaller"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

const ticketLifetime = 30 * time.Second

var (
	errOtherInstance = errors.New("O piloto está disponível apenas na instância de teste configurada.")
	errOffline       = errors.New("Conecte a instância de teste ao WhatsApp e tente novamente.")
	errConsoleInUse  = errors.New("Feche a outra aba de chamadas antes de conectar.")
)

// Pilot attaches calls to the existing WhatsApp client for one opt-in test instance.
type Pilot struct {
	instanceID string
	mu         sync.Mutex
	binding    *binding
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

// The pilot mutex guards the binding, ticket and console slot. Each call is
// managed by its console's event loop.
type binding struct {
	ctx         context.Context
	cancel      context.CancelFunc
	ready       func() bool
	dial        func(context.Context, string) (voiceCall, error)
	ticket      string
	ticketUntil time.Time
	console     *console
}

func New(instanceID string) *Pilot {
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		return nil
	}
	return &Pilot{instanceID: instanceID}
}

// Attach must run before the WhatsApp receive loop starts. The returned
// cleanup closes the console for this client generation.
func (p *Pilot) Attach(instanceID string, wa *whatsmeow.Client) func() {
	if p == nil || instanceID != p.instanceID {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	caller := meowcaller.NewClient(wa)
	session := &binding{
		ctx:    ctx,
		cancel: cancel,
		ready:  func() bool { return wa.IsConnected() && wa.IsLoggedIn() },
		dial: func(ctx context.Context, number string) (voiceCall, error) {
			return caller.Call(ctx, number)
		},
	}
	caller.OnIncomingCall(func(call *meowcaller.Call) {
		if _, group := call.GroupState(); group || call.IsVideo() {
			return
		}
		p.offer(session, call)
	})

	p.mu.Lock()
	previous := p.binding
	p.binding = session
	p.mu.Unlock()
	if previous != nil {
		previous.cancel()
	}

	return func() {
		cancel()
		caller.OnIncomingCall(nil)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.binding == session {
			p.binding = nil
		}
	}
}

func (p *Pilot) offer(session *binding, call voiceCall) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.binding != session || session.console == nil || session.ctx.Err() != nil {
		return
	}
	// Keep the Whatsmeow event handler independent of the browser's speed.
	select {
	case session.console.offers <- call:
	default:
	}
}

func (p *Pilot) issueTicket(instanceID string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if instanceID != p.instanceID {
		return "", errOtherInstance
	}
	session := p.binding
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
	p.mu.Lock()
	defer p.mu.Unlock()
	session := p.binding
	if session == nil || session.ctx.Err() != nil || !session.ready() || session.console != nil {
		return nil, nil
	}
	if session.ticket == "" || time.Now().After(session.ticketUntil) ||
		subtle.ConstantTimeCompare([]byte(session.ticket), []byte(ticket)) != 1 {
		return nil, nil
	}

	session.ticket = ""
	operator := &console{
		ctx:    session.ctx,
		dial:   session.dial,
		offers: make(chan voiceCall, 1),
	}
	session.console = operator
	return session, operator
}
