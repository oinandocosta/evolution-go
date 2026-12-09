package pilot

import (
	"context"
	"testing"

	"github.com/purpshell/meowcaller"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type contactStoreFixture struct {
	store.NoopStore
	contacts map[types.JID]types.ContactInfo
	numbers  map[types.JID]types.JID
}

func (f *contactStoreFixture) GetContact(_ context.Context, jid types.JID) (types.ContactInfo, error) {
	return f.contacts[jid], nil
}

func (f *contactStoreFixture) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	return f.numbers[lid], nil
}

func testContactDevice(contacts map[types.JID]types.ContactInfo, numbers map[types.JID]types.JID) *store.Device {
	fixture := &contactStoreFixture{contacts: contacts, numbers: numbers}
	return &store.Device{Contacts: fixture, LIDs: fixture}
}

func TestIncomingOfferMatchesCallAndPeer(t *testing.T) {
	lid := types.NewJID("123456789", types.HiddenUserServer)
	phone := types.NewJID("15550100002", types.DefaultUserServer)
	call := newTestCall("incoming-id", meowcaller.CallPhaseRinging)
	call.peer = lid
	event := &events.CallOffer{BasicCallMeta: types.BasicCallMeta{
		CallID: call.ID(), CallCreator: lid, CallCreatorAlt: phone,
	}}
	var offer offerContact
	offer.observe(event)
	if got := offer.take(newTestCall("different-call", meowcaller.CallPhaseRinging)); !got.IsEmpty() {
		t.Fatalf("contact was shared across calls: %v", got)
	}
	if got := offer.take(call); got != phone {
		t.Fatalf("offer phone = %v, want %v", got, phone)
	}
	if got := offer.take(call); !got.IsEmpty() {
		t.Fatalf("offer metadata was reused: %v", got)
	}
	event.CallCreator = types.NewJID("234567890", types.HiddenUserServer)
	offer.observe(event)
	if got := offer.take(call); !got.IsEmpty() {
		t.Fatalf("another caller's phone was returned: %v", got)
	}
}

func TestLookupIncomingContactUsesOfferOrLocalMapping(t *testing.T) {
	lid := types.NewJID("123456789", types.HiddenUserServer)
	phone := types.NewJID("15550100002", types.DefaultUserServer)
	contacts := map[types.JID]types.ContactInfo{
		lid:   {PushName: "Nome do WhatsApp"},
		phone: {FullName: "Nome na agenda"},
	}
	want := callContact{number: "+15550100002", name: "Nome na agenda"}
	device := testContactDevice(contacts, nil)
	if got := lookupCallContact(t.Context(), device, lid, phone); got != want {
		t.Fatalf("known offer identity = %+v, want %+v", got, want)
	}
	if got := lookupCallContact(t.Context(), device, lid, types.EmptyJID); got != (callContact{name: "Nome do WhatsApp"}) {
		t.Fatalf("LID with name only = %+v", got)
	}
	device = testContactDevice(contacts, map[types.JID]types.JID{lid: phone})
	if got := lookupCallContact(t.Context(), device, lid, types.EmptyJID); got != want {
		t.Fatalf("contact using local LID mapping = %+v, want %+v", got, want)
	}
	if got := lookupCallContact(t.Context(), nil, lid, types.EmptyJID); got != (callContact{}) {
		t.Fatalf("unmapped LID is not a phone: %+v", got)
	}
}
