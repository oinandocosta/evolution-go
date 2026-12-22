package storage_interfaces

import (
	"context"
	"net/url"
	"strings"
)

// MediaStorage defines the contract for storing and retrieving media files
type MediaStorage interface {
	// Store saves the media data and returns a URL to access it
	Store(ctx context.Context, data []byte, fileName string, contentType string) (string, error)

	// Delete removes the stored media
	Delete(ctx context.Context, fileName string) error

	// GetURL returns a URL for accessing the media
	GetURL(ctx context.Context, fileName string) (string, error)
}

// ScopedMediaName isolates object keys by the provider instance. Escaping also
// prevents slashes and dot segments from altering the namespace.
func ScopedMediaName(instanceID, messageID, extension string) string {
	return escapeMediaComponent(instanceID) + "/" + escapeMediaComponent(messageID) + url.PathEscape(extension)
}

func escapeMediaComponent(value string) string {
	return strings.ReplaceAll(url.PathEscape(value), ".", "%2E")
}
