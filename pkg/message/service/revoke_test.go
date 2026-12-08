package message_service

import (
	"errors"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestRevokeParticipant(t *testing.T) {
	group := types.NewJID("123456", types.GroupServer)
	ownID := types.NewJID("15550100001", types.DefaultUserServer)
	client := &whatsmeow.Client{Store: &store.Device{ID: &ownID}}
	const messageID = "test-message"
	for _, tc := range []struct {
		name        string
		chat        types.JID
		participant string
		want        string
		invalid     bool
	}{
		{name: "existing private delete", chat: ownID},
		{name: "existing group delete", chat: group},
		{name: "group sender with phone JID", chat: group, participant: "+15550100002@s.whatsapp.net", want: "15550100002@s.whatsapp.net"},
		{name: "group sender with LID", chat: group, participant: "234567:4@lid", want: "234567@lid"},
		{name: "private chat with participant rejected", chat: ownID, participant: "234567@lid", invalid: true},
		{name: "group as participant rejected", chat: group, participant: group.String(), invalid: true},
		{name: "malformed phone JID rejected", chat: group, participant: "contact@s.whatsapp.net", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender, err := revokeParticipant(tc.chat, tc.participant)
			if tc.invalid {
				if !errors.Is(err, ErrInvalidRevokeParticipant) {
					t.Fatalf("got error %v, want ErrInvalidRevokeParticipant", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			key := client.BuildRevoke(tc.chat, sender, messageID).GetProtocolMessage().GetKey()
			if key.GetParticipant() != tc.want || key.GetFromMe() != (tc.want == "") {
				t.Fatalf("wrong revoke key: %v", key)
			}
		})
	}
}
