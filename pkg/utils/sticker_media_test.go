package utils

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestStickerMediaMIMETypePreservesOriginalBytes(t *testing.T) {
	// Two synthetic WebP frames, which must remain animated in webhook files.
	animated, err := base64.StdEncoding.DecodeString("UklGRoQAAABXRUJQVlA4WAoAAAACAAAABwAABwAAQU5JTQYAAAAAAAAAAABBTk1GKAAAAAAAAAAAAAcAAAcAAGQAAAJWUDhMDwAAAC8HwAEABxD9j/4HIqL/AQBBTk1GKAAAAAAAAAAAAAcAAAcAAGQAAABWUDhMDwAAAC8HwAEABxDR//4HIqL/AQA=")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, declared, want string
		data                 []byte
	}{
		{"animated WebP", "image/webp", "image/webp", animated},
		{"legacy mismatched WebP", "image/png", "image/webp", animated},
		{"legacy PNG", "image/png", "image/png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}},
		{"declared additional format", "application/json", "application/json", []byte(`{"sticker":{}}`)},
		{"missing MIME", "", "image/webp", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			original := append([]byte(nil), test.data...)
			if got := StickerMediaMIMEType(test.data, test.declared); got != test.want {
				t.Fatalf("got MIME %q, want %q", got, test.want)
			}
			if !bytes.Equal(original, test.data) {
				t.Fatal("sticker bytes changed while detecting media type")
			}
		})
	}
}
