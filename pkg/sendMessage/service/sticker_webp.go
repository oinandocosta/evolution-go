package send_service

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"net/http"
	"time"

	"github.com/chai2010/webp"
)

const maxStickerDownloadBytes = 10 << 20

var stickerHTTPClient = &http.Client{Timeout: 30 * time.Second}

func prepareStickerWebP(url string) ([]byte, bool, error) {
	resp, err := stickerHTTPClient.Get(url)
	if err != nil {
		return nil, false, fmt.Errorf("fetch sticker: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, false, fmt.Errorf("fetch sticker: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxStickerDownloadBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("read sticker: %w", err)
	}
	if len(data) > maxStickerDownloadBytes {
		return nil, false, fmt.Errorf("sticker exceeds the 10 MiB download limit")
	}

	if http.DetectContentType(data) == "image/webp" {
		if uint64(binary.LittleEndian.Uint32(data[4:8]))+8 > uint64(len(data)) {
			return nil, false, fmt.Errorf("truncated WebP sticker")
		}
		if _, _, _, err := webp.GetInfo(data); err != nil {
			return nil, false, fmt.Errorf("invalid WebP sticker: %w", err)
		}
		// The animation flag is bit 1 in the first payload byte of a VP8X chunk.
		animated := len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
		return data, animated, nil
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("decode sticker: %w", err)
	}
	var encoded bytes.Buffer
	if err := webp.Encode(&encoded, img, &webp.Options{Quality: 80}); err != nil {
		return nil, false, fmt.Errorf("encode sticker: %w", err)
	}
	return encoded.Bytes(), false, nil
}
