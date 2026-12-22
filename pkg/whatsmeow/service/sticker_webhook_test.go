package whatsmeow_service

import (
	"encoding/json"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestIncomingStickerPreservesDownloadMetadataWithoutWebhookFiles(t *testing.T) {
	for _, test := range []struct {
		name string
		wrap func(*waE2E.Message) *waE2E.Message
	}{
		{"direct", func(msg *waE2E.Message) *waE2E.Message { return msg }},
		{"audio sticker wrapper", func(msg *waE2E.Message) *waE2E.Message {
			return &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{Message: msg}}
		}},
		{"associated child wrapper", func(msg *waE2E.Message) *waE2E.Message {
			return &waE2E.Message{AssociatedChildMessage: &waE2E.FutureProofMessage{Message: msg}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sticker := &waE2E.StickerMessage{
				URL: proto.String("https://example.test/sticker"), DirectPath: proto.String("/sticker"),
				Mimetype: proto.String("image/webp"), IsAnimated: proto.Bool(true), FileLength: proto.Uint64(160),
				MediaKey: []byte{1, 2, 3}, FileSHA256: []byte{4, 5, 6}, FileEncSHA256: []byte{7, 8, 9},
				Width: proto.Uint32(512), Height: proto.Uint32(512),
			}
			wire := test.wrap(&waE2E.Message{StickerMessage: sticker})
			info := editTestInfo()
			info.Type, info.MediaType = "media", "sticker"
			handler, capture := editHandlerFixture(t, nil)
			handler.myEventHandler(&events.Message{Info: info, Message: wire, RawMessage: wire})
			data := capturedEditWebhook(t, capture)
			messageJSON, err := json.Marshal(data["Message"])
			if err != nil {
				t.Fatal(err)
			}
			var decoded waE2E.Message
			if err := json.Unmarshal(messageJSON, &decoded); err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(wire, &decoded) {
				t.Fatalf("sticker download metadata changed: %s", messageJSON)
			}
			if data["Info"].(map[string]interface{})["MediaType"] != "sticker" {
				t.Fatal("sticker media classification lost")
			}
		})
	}
}
