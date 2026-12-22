package send_service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestQuotedContextPreview(t *testing.T) {
	var jpegBuffer bytes.Buffer
	if err := jpeg.Encode(&jpegBuffer, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	thumbnail := jpegBuffer.Bytes()
	encodedThumbnail := base64.StdEncoding.EncodeToString(thumbnail)
	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	stickerThumbnail := pngBuffer.Bytes()
	encodedStickerThumbnail := base64.StdEncoding.EncodeToString(stickerThumbnail)

	tests := []struct {
		name    string
		preview string
		want    *waE2E.Message
	}{
		{"legacy", ``, &waE2E.Message{Conversation: proto.String("")}},
		{"conversation", `,"quotedMessage":{"conversation":"Original"}`, &waE2E.Message{Conversation: proto.String("Original")}},
		{"extended text", `,"quotedMessage":{"extendedTextMessage":{"text":"Original"}}`, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Original")}}},
		{"image", `,"quotedMessage":{"imageMessage":{"caption":"Foto","mimetype":"image/jpeg","jpegThumbnail":"` + encodedThumbnail + `"}}`, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Foto"), Mimetype: proto.String("image/jpeg"), JPEGThumbnail: thumbnail}}},
		{"audio", `,"quotedMessage":{"audioMessage":{"mimetype":"audio/ogg","seconds":12,"ptt":true}}`, &waE2E.Message{AudioMessage: &waE2E.AudioMessage{Mimetype: proto.String("audio/ogg"), Seconds: proto.Uint32(12), PTT: proto.Bool(true)}}},
		{"video", `,"quotedMessage":{"videoMessage":{"caption":"Vídeo","mimetype":"video/mp4","seconds":14,"jpegThumbnail":"` + encodedThumbnail + `"}}`, &waE2E.Message{VideoMessage: &waE2E.VideoMessage{Caption: proto.String("Vídeo"), Mimetype: proto.String("video/mp4"), Seconds: proto.Uint32(14), JPEGThumbnail: thumbnail}}},
		{"document", `,"quotedMessage":{"documentMessage":{"caption":"Arquivo","fileName":"manual.pdf","mimetype":"application/pdf","jpegThumbnail":"` + encodedThumbnail + `"}}`, &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Caption: proto.String("Arquivo"), FileName: proto.String("manual.pdf"), Mimetype: proto.String("application/pdf"), JPEGThumbnail: thumbnail}}},
		{"sticker", `,"quotedMessage":{"stickerMessage":{"mimetype":"image/webp","isAnimated":true,"width":512,"height":512,"pngThumbnail":"` + encodedStickerThumbnail + `"}}`, &waE2E.Message{StickerMessage: &waE2E.StickerMessage{Mimetype: proto.String("image/webp"), IsAnimated: proto.Bool(true), Width: proto.Uint32(512), Height: proto.Uint32(512), PngThumbnail: stickerThumbnail}}},
		{"image without original", `,"quotedMessage":{"imageMessage":{}}`, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var data TextStruct
			payload := `{"number":"group@g.us","text":"Resposta","quoted":{"messageId":"original-id","participant":"1234@lid"` + test.preview + `}}`
			if err := json.Unmarshal([]byte(payload), &data); err != nil {
				t.Fatal(err)
			}
			if err := data.Quoted.ValidatePreview(); err != nil {
				t.Fatal(err)
			}
			contextInfo := data.Quoted.contextInfo()
			wire, err := proto.Marshal(contextInfo)
			if err != nil {
				t.Fatal(err)
			}
			var decoded waE2E.ContextInfo
			if err := proto.Unmarshal(wire, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.GetStanzaID() != "original-id" || decoded.GetParticipant() != "1234@lid" || !proto.Equal(decoded.GetQuotedMessage(), test.want) {
				t.Fatalf("unexpected wire context: %v", &decoded)
			}
		})
	}
}

func TestQuotedPreviewRejectsInvalidContent(t *testing.T) {
	for name, input := range map[string]string{
		"multiple variants":  `{"conversation":"text","imageMessage":{}}`,
		"empty":              `{}`,
		"media key":          `{"imageMessage":{"mediaKey":"AAAA"}}`,
		"URL":                `{"videoMessage":{"URL":"https://example.test"}}`,
		"file body":          `{"documentMessage":{"file":"AAA"}}`,
		"nested context":     `{"extendedTextMessage":{"text":"text","contextInfo":{}}}`,
		"oversized text":     `{"conversation":"` + strings.Repeat("a", maxQuotedTextBytes+1) + `"}`,
		"oversized JSON":     `{"conversation":"` + strings.Repeat("a", maxQuotedJSONBytes+1) + `"}`,
		"oversized thumb":    `{"imageMessage":{"jpegThumbnail":"` + base64.StdEncoding.EncodeToString(make([]byte, maxQuotedThumbnailBytes+1)) + `"}}`,
		"non-JPEG":           `{"imageMessage":{"jpegThumbnail":"AAAA"}}`,
		"non-PNG":            `{"stickerMessage":{"pngThumbnail":"AAAA"}}`,
		"sticker media key":  `{"stickerMessage":{"mediaKey":"AAAA"}}`,
		"sticker dimensions": `{"stickerMessage":{"width":100000}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var decoded QuotedMessagePreview
			if err := json.Unmarshal([]byte(input), &decoded); err == nil {
				t.Fatal("invalid preview accepted")
			}
		})
	}
	var missingReference QuotedStruct
	if err := json.Unmarshal([]byte(`{"messageId":"id","quotedMessage":{"conversation":"text"}}`), &missingReference); err != nil {
		t.Fatal(err)
	}
	if err := missingReference.ValidatePreview(); err == nil {
		t.Fatal("preview without participant accepted")
	}
}
