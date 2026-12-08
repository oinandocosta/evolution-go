package whatsmeow_service

import (
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/evolution-foundation/evolution-go/pkg/config"
)

func TestGetAuthContainerRetryAndReuse(t *testing.T) {
	directory := t.TempDir()
	service := whatsmeowService{
		config:         &config.Config{},
		exPath:         directory,
		storeContainer: &storeContainerHolder{},
	}

	// SQLite does not create missing directories, so Upgrade fails here.
	if _, err := service.getStoreContainer(); err == nil {
		t.Fatal("expected an error for a missing directory, got nil")
	}
	if service.storeContainer.container != nil {
		t.Fatal("failed container was cached")
	}

	if err := os.Mkdir(filepath.Join(directory, "dbdata"), 0o700); err != nil {
		t.Fatal(err)
	}
	c1, err := service.getStoreContainer()
	if err != nil {
		t.Fatalf("retry after a failure should succeed instead of returning a cached error: %v", err)
	}
	if c1 == nil {
		t.Fatal("nil container after success")
	}
	t.Cleanup(func() { _ = c1.Close() })

	c2, err := service.getStoreContainer()
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if c1 != c2 {
		t.Fatal("container was not reused; expected the shared instance")
	}
}
