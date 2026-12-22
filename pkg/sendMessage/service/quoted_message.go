package send_service

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/jpeg"
	"image/png"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

const (
	maxQuotedJSONBytes      = 64 * 1024
	maxQuotedTextBytes      = 16 * 1024
	maxQuotedThumbnailBytes = 16 * 1024
)

// QuotedMessagePreview is the allowlist of metadata needed for a WhatsApp
// reply preview. It deliberately excludes media credentials, file bodies,
// nested ContextInfo and every other field of the wire message.
type QuotedMessagePreview struct {
	Conversation        *string                `json:"conversation,omitempty"`
	ExtendedTextMessage *QuotedTextPreview     `json:"extendedTextMessage,omitempty"`
	ImageMessage        *QuotedImagePreview    `json:"imageMessage,omitempty"`
	AudioMessage        *QuotedAudioPreview    `json:"audioMessage,omitempty"`
	VideoMessage        *QuotedVideoPreview    `json:"videoMessage,omitempty"`
	DocumentMessage     *QuotedDocumentPreview `json:"documentMessage,omitempty"`
	StickerMessage      *QuotedStickerPreview  `json:"stickerMessage,omitempty"`
}

type QuotedTextPreview struct {
	Text *string `json:"text,omitempty"`
}

type QuotedImagePreview struct {
	Caption       *string `json:"caption,omitempty"`
	Mimetype      *string `json:"mimetype,omitempty"`
	JPEGThumbnail []byte  `json:"jpegThumbnail,omitempty"`
}

type QuotedAudioPreview struct {
	Mimetype *string `json:"mimetype,omitempty"`
	Seconds  *uint32 `json:"seconds,omitempty"`
	PTT      *bool   `json:"ptt,omitempty"`
}

type QuotedVideoPreview struct {
	Caption       *string `json:"caption,omitempty"`
	Mimetype      *string `json:"mimetype,omitempty"`
	Seconds       *uint32 `json:"seconds,omitempty"`
	JPEGThumbnail []byte  `json:"jpegThumbnail,omitempty"`
}

type QuotedDocumentPreview struct {
	Caption       *string `json:"caption,omitempty"`
	FileName      *string `json:"fileName,omitempty"`
	Mimetype      *string `json:"mimetype,omitempty"`
	JPEGThumbnail []byte  `json:"jpegThumbnail,omitempty"`
}

type QuotedStickerPreview struct {
	Mimetype     *string `json:"mimetype,omitempty"`
	IsAnimated   *bool   `json:"isAnimated,omitempty"`
	Width        *uint32 `json:"width,omitempty"`
	Height       *uint32 `json:"height,omitempty"`
	PNGThumbnail []byte  `json:"pngThumbnail,omitempty"`
}

func (preview *QuotedMessagePreview) UnmarshalJSON(data []byte) error {
	if len(data) > maxQuotedJSONBytes {
		return errors.New("quoted.quotedMessage exceeds 64 KiB")
	}
	type plainPreview QuotedMessagePreview
	var decoded plainPreview
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*preview = QuotedMessagePreview(decoded)
	return preview.validate()
}

func (preview *QuotedMessagePreview) validate() error {
	if preview == nil {
		return nil
	}
	variants := 0
	var text, mime, fileName *string
	var thumbnail []byte
	if preview.Conversation != nil {
		variants++
		text = preview.Conversation
	}
	if msg := preview.ExtendedTextMessage; msg != nil {
		variants++
		text = msg.Text
	}
	if msg := preview.ImageMessage; msg != nil {
		variants++
		text, mime, thumbnail = msg.Caption, msg.Mimetype, msg.JPEGThumbnail
	}
	if msg := preview.AudioMessage; msg != nil {
		variants++
		mime = msg.Mimetype
	}
	if msg := preview.VideoMessage; msg != nil {
		variants++
		text, mime, thumbnail = msg.Caption, msg.Mimetype, msg.JPEGThumbnail
	}
	if msg := preview.DocumentMessage; msg != nil {
		variants++
		text, mime, fileName, thumbnail = msg.Caption, msg.Mimetype, msg.FileName, msg.JPEGThumbnail
	}
	if msg := preview.StickerMessage; msg != nil {
		variants++
		mime = msg.Mimetype
		if (msg.Width != nil && *msg.Width > 4096) || (msg.Height != nil && *msg.Height > 4096) {
			return errors.New("quoted sticker dimensions exceed 4096 pixels")
		}
		if len(msg.PNGThumbnail) > 0 {
			if len(msg.PNGThumbnail) > maxQuotedThumbnailBytes {
				return errors.New("quoted message thumbnail exceeds 16 KiB")
			}
			config, err := png.DecodeConfig(bytes.NewReader(msg.PNGThumbnail))
			if err != nil || config.Width > 1024 || config.Height > 1024 {
				return errors.New("quoted sticker thumbnail must be a PNG up to 1024 by 1024 pixels")
			}
		}
	}
	if variants != 1 {
		return errors.New("quoted.quotedMessage must contain exactly one message type")
	}
	if text != nil && len(*text) > maxQuotedTextBytes {
		return errors.New("quoted message text exceeds 16 KiB")
	}
	if mime != nil && len(*mime) > 256 {
		return errors.New("quoted message MIME type exceeds 256 bytes")
	}
	if fileName != nil && len(*fileName) > 1024 {
		return errors.New("quoted message filename exceeds 1024 bytes")
	}
	if len(thumbnail) > 0 {
		if len(thumbnail) > maxQuotedThumbnailBytes {
			return errors.New("quoted message thumbnail exceeds 16 KiB")
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(thumbnail))
		if err != nil || config.Width > 1024 || config.Height > 1024 {
			return errors.New("quoted message thumbnail must be a JPEG up to 1024 by 1024 pixels")
		}
	}
	return nil
}

func (preview *QuotedMessagePreview) message() *waE2E.Message {
	if preview == nil {
		// Preserve the historical ID/participant-only request behavior.
		return &waE2E.Message{Conversation: proto.String("")}
	}
	switch {
	case preview.Conversation != nil:
		return &waE2E.Message{Conversation: preview.Conversation}
	case preview.ExtendedTextMessage != nil:
		return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: preview.ExtendedTextMessage.Text}}
	case preview.ImageMessage != nil:
		msg := preview.ImageMessage
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: msg.Caption, Mimetype: msg.Mimetype, JPEGThumbnail: msg.JPEGThumbnail}}
	case preview.AudioMessage != nil:
		msg := preview.AudioMessage
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{Mimetype: msg.Mimetype, Seconds: msg.Seconds, PTT: msg.PTT}}
	case preview.VideoMessage != nil:
		msg := preview.VideoMessage
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{Caption: msg.Caption, Mimetype: msg.Mimetype, Seconds: msg.Seconds, JPEGThumbnail: msg.JPEGThumbnail}}
	case preview.DocumentMessage != nil:
		msg := preview.DocumentMessage
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Caption: msg.Caption, FileName: msg.FileName, Mimetype: msg.Mimetype, JPEGThumbnail: msg.JPEGThumbnail}}
	case preview.StickerMessage != nil:
		msg := preview.StickerMessage
		return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{Mimetype: msg.Mimetype, IsAnimated: msg.IsAnimated, Width: msg.Width, Height: msg.Height, PngThumbnail: msg.PNGThumbnail}}
	default:
		return &waE2E.Message{Conversation: proto.String("")}
	}
}

// ValidatePreview keeps legacy ID-only callers unchanged, and requires a
// complete reply reference whenever a caller supplies its own preview.
func (quoted QuotedStruct) ValidatePreview() error {
	if quoted.QuotedMessage == nil {
		return nil
	}
	if strings.TrimSpace(quoted.MessageID) == "" || strings.TrimSpace(quoted.Participant) == "" {
		return errors.New("quoted.messageId and quoted.participant are required with quoted.quotedMessage")
	}
	return quoted.QuotedMessage.validate()
}

func (quoted QuotedStruct) contextInfo() *waE2E.ContextInfo {
	return &waE2E.ContextInfo{
		StanzaID:      proto.String(quoted.MessageID),
		Participant:   proto.String(quoted.Participant),
		QuotedMessage: quoted.QuotedMessage.message(),
	}
}
