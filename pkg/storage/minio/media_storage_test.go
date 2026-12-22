package minio_storage

import (
	"context"
	"strings"
	"testing"

	storage_interfaces "github.com/evolution-foundation/evolution-go/pkg/storage/interfaces"
)

func TestScopedMediaKeysKeepInstancesSeparate(t *testing.T) {
	a := generateFilePath(storage_interfaces.ScopedMediaName("instance-a", "same-message", ".png"))
	b := generateFilePath(storage_interfaces.ScopedMediaName("instance-b", "same-message", ".png"))
	if a == b || a != "evolution-go-medias/instance-a/same-message.png" {
		t.Fatalf("unexpected object keys: %q, %q", a, b)
	}
	name := storage_interfaces.ScopedMediaName("../another", "a/b", ".png")
	if strings.Count(name, "/") != 1 || strings.Contains(name, "..") {
		t.Fatal("unescaped object key")
	}
	storage := &MinioMediaStorage{}
	legacy, err := storage.resolveFilePath(context.Background(), "same-message.png")
	if err != nil || legacy != "evolution-go-medias/same-message.png" {
		t.Fatalf("legacy resolve: %q, %v", legacy, err)
	}
	resolved, err := storage.resolveFilePath(context.Background(), a)
	if err != nil || resolved != a {
		t.Fatalf("scoped resolve: %q, %v", resolved, err)
	}
}
