package whatsmeow_service

import (
	"encoding/json"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestAnnotateQuotedMessage(t *testing.T) {
	contextInfo := &waE2E.ContextInfo{
		StanzaID:      proto.String("original-id"),
		Participant:   proto.String("1234@lid"),
		QuotedMessage: &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{FileName: proto.String("manual.pdf")}},
	}
	for name, message := range map[string]*waE2E.Message{
		"text":     {ExtendedTextMessage: &waE2E.ExtendedTextMessage{ContextInfo: contextInfo}},
		"image":    {ImageMessage: &waE2E.ImageMessage{ContextInfo: contextInfo}},
		"audio":    {AudioMessage: &waE2E.AudioMessage{ContextInfo: contextInfo}},
		"video":    {VideoMessage: &waE2E.VideoMessage{ContextInfo: contextInfo}},
		"ptv":      {PtvMessage: &waE2E.VideoMessage{ContextInfo: contextInfo}},
		"document": {DocumentMessage: &waE2E.DocumentMessage{ContextInfo: contextInfo}},
		"sticker":  {StickerMessage: &waE2E.StickerMessage{ContextInfo: contextInfo}},
		"audio sticker wrapper": {AudioStickerMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
			StickerMessage: &waE2E.StickerMessage{ContextInfo: contextInfo},
		}}},
		"associated sticker wrapper": {AssociatedChildMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
			StickerMessage: &waE2E.StickerMessage{ContextInfo: contextInfo},
		}}},
		"wrapped document": {DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
			DocumentMessage: &waE2E.DocumentMessage{ContextInfo: contextInfo},
		}}},
	} {
		t.Run(name, func(t *testing.T) {
			data := make(map[string]interface{})
			annotateQuotedMessage(data, message)
			encoded, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			const expected = `{"isQuoted":true,"quoted":{"participant":"1234@lid","quotedMessage":{"documentMessage":{"fileName":"manual.pdf"}},"stanzaID":"original-id"}}`
			if string(encoded) != expected {
				t.Fatalf("unexpected quote webhook: %s", encoded)
			}
		})
	}
}

func TestAnnotateQuoteWithoutOriginal(t *testing.T) {
	data := make(map[string]interface{})
	annotateQuotedMessage(data, &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("original-id"), Participant: proto.String("1234@lid")},
	}})
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"isQuoted":true,"quoted":{"participant":"1234@lid","stanzaID":"original-id"}}` {
		t.Fatalf("unexpected missing-original quote: %s", encoded)
	}
	data = make(map[string]interface{})
	annotateQuotedMessage(data, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{"1234@lid"}},
	}})
	if len(data) != 0 {
		t.Fatal("non-reply message was marked as quoted")
	}
	annotateQuotedMessage(data, nil)
}
