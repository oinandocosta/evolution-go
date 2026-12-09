package send_service

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chai2010/webp"
)

func TestPrepareStickerWebP(t *testing.T) {
	// Two lossless synthetic frames, one red and one blue.
	animated, err := base64.StdEncoding.DecodeString("UklGRoQAAABXRUJQVlA4WAoAAAACAAAABwAABwAAQU5JTQYAAAAAAAAAAABBTk1GKAAAAAAAAAAAAAcAAAcAAGQAAAJWUDhMDwAAAC8HwAEABxD9j/4HIqL/AQBBTk1GKAAAAAAAAAAAAAcAAAcAAGQAAABWUDhMDwAAAC8HwAEABxDR//4HIqL/AQA=")
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var still, pngImage bytes.Buffer
	if err := webp.Encode(&still, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngImage, img); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name      string
		body      []byte
		animated  bool
		unchanged bool
		wantError bool
	}{
		{name: "animated WebP", body: animated, animated: true, unchanged: true},
		{name: "static WebP", body: still.Bytes(), unchanged: true},
		{name: "PNG conversion", body: pngImage.Bytes()},
		{name: "truncated WebP", body: animated[:30], wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(test.body)
			}))
			defer server.Close()

			got, isAnimated, err := prepareStickerWebP(server.URL)
			if test.wantError {
				if err == nil {
					t.Fatal("expected a download or container error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if isAnimated != test.animated || http.DetectContentType(got) != "image/webp" {
				t.Errorf("got animated=%v and type=%q", isAnimated, http.DetectContentType(got))
			}
			if test.unchanged && !bytes.Equal(got, test.body) {
				t.Error("existing WebP was changed")
			}
		})
	}
}
