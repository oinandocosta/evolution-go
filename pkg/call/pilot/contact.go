package pilot

import (
	"context"
	"strings"
	"sync"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type incomingOffer struct {
	call      voiceCall
	alternate types.JID
}

type callContact struct {
	number string
	name   string
}

// Whatsmeow dispatches an offer to handlers in registration order. Capture
// the metadata before MeowCaller turns the offer into a live call.
type offerContact struct {
	mu   sync.Mutex
	meta types.BasicCallMeta
}

func (o *offerContact) observe(event any) {
	offer, ok := event.(*events.CallOffer)
	if !ok {
		return
	}
	o.mu.Lock()
	o.meta = offer.BasicCallMeta
	o.mu.Unlock()
}

func (o *offerContact) take(call voiceCall) types.JID {
	o.mu.Lock()
	defer o.mu.Unlock()
	meta := o.meta
	if meta.CallID == "" || meta.CallID != call.ID() {
		return types.EmptyJID
	}
	o.meta = types.BasicCallMeta{}
	creator := meta.CallCreator
	if creator.IsEmpty() {
		creator = meta.From
	}
	if creator.ToNonAD() != call.Peer().ToNonAD() || !meta.GroupJID.IsEmpty() {
		return types.EmptyJID
	}
	return meta.CallCreatorAlt
}

func numberForJID(jid types.JID) string {
	if jid.Server == types.DefaultUserServer && !strings.HasPrefix(jid.User, "+") && phoneNumber.MatchString(jid.User) {
		return "+" + jid.User
	}
	return ""
}

func contactAlias(peer, candidate types.JID) types.JID {
	if peer.Server == types.HiddenUserServer && numberForJID(candidate) != "" ||
		peer.Server == types.DefaultUserServer && candidate.Server == types.HiddenUserServer && candidate.User != "" {
		return candidate.ToNonAD()
	}
	return types.EmptyJID
}

func lookupCallContact(ctx context.Context, device *store.Device, peer, alternate types.JID) callContact {
	peer = peer.ToNonAD()
	alternate = contactAlias(peer, alternate)
	if alternate.IsEmpty() && device != nil && device.LIDs != nil {
		if mapped, err := device.GetAltJID(ctx, peer); err == nil {
			alternate = contactAlias(peer, mapped)
		}
	}
	result := callContact{number: numberForJID(peer)}
	if result.number == "" {
		result.number = numberForJID(alternate)
	}
	if device == nil || device.Contacts == nil {
		return result
	}
	var firstName, profileName string
	for _, address := range []types.JID{peer, alternate} {
		if address.IsEmpty() {
			continue
		}
		contact, err := device.Contacts.GetContact(ctx, address)
		if err != nil {
			continue
		}
		if fullName := strings.TrimSpace(contact.FullName); fullName != "" {
			result.name = fullName
			return result
		}
		if firstName == "" {
			firstName = strings.TrimSpace(contact.FirstName)
		}
		if profileName == "" {
			profileName = strings.TrimSpace(contact.BusinessName)
			if profileName == "" {
				profileName = strings.TrimSpace(contact.PushName)
			}
		}
	}
	result.name = firstName
	if result.name == "" {
		result.name = profileName
	}
	return result
}
