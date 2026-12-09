package whatsmeow_service

import (
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestCompanionMessageUsesDestinationChat(t *testing.T) {
	for _, tc := range []struct {
		name, chat, destination, want string
		group                         bool
	}{
		{name: "outbound with own chat", chat: "100@lid", destination: "200@lid", want: "200@lid"},
		{name: "outbound already addressed", chat: "200@lid", want: "200@lid"},
		{name: "group conversation", chat: "300@g.us", destination: "200@lid", want: "300@g.us", group: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := editTestInfo()
			info.ID, info.Edit, info.IsFromMe, info.IsGroup = "companion-message", "", true, tc.group
			info.Chat, _ = types.ParseJID(tc.chat)
			if tc.destination != "" {
				info.DeviceSentMeta = &types.DeviceSentMeta{DestinationJID: tc.destination}
			}
			body := "Mensagem de teste"
			event := &events.Message{Info: info, Message: &waE2E.Message{Conversation: &body}}
			handler, capture := editHandlerFixture(t, nil)
			handler.myEventHandler(event)
			data := capturedEditWebhook(t, capture)
			normalized := data["Info"].(map[string]interface{})
			if normalized["Chat"] != tc.want || normalized["Sender"] != info.SenderAlt.ToNonAD().String() {
				t.Fatalf("unexpected webhook addresses: %v", normalized)
			}
			if !reflect.DeepEqual(info, event.Info) {
				t.Fatal("the original event was changed")
			}
		})
	}
}
