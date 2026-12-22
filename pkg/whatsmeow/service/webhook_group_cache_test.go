package whatsmeow_service

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
)

func TestWebhookGroupInfoCacheReusesSnapshotAndInvalidates(t *testing.T) {
	var c webhookGroupInfoCache
	jid := types.NewJID("123456", types.GroupServer)
	calls := 0
	fetch := func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		calls++
		return &types.GroupInfo{JID: jid}, nil
	}
	first := c.get(context.Background(), jid, fetch)
	if first == nil || c.get(context.Background(), jid, fetch) != first || calls != 1 {
		t.Fatal("consecutive messages did not reuse metadata")
	}
	c.invalidate(jid)
	second := c.get(context.Background(), jid, fetch)
	if second == nil || first == second || calls != 2 {
		t.Fatal("membership event did not force a fresh lookup")
	}
	c.entries[jid].expires = time.Now().Add(-time.Second)
	if c.get(context.Background(), jid, fetch) == second || calls != 3 {
		t.Fatal("expired metadata was reused")
	}
}

func TestWebhookGroupInfoCacheDoesNotRetainFailures(t *testing.T) {
	var c webhookGroupInfoCache
	jid := types.NewJID("123456", types.GroupServer)
	failure := func(_ context.Context, _ types.JID) (*types.GroupInfo, error) {
		return nil, errors.New("unavailable")
	}
	if c.get(context.Background(), jid, failure) != nil || len(c.entries) != 0 {
		t.Fatal("failed metadata lookup was cached")
	}
	if c.get(context.Background(), jid, func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		return &types.GroupInfo{JID: jid}, nil
	}) == nil {
		t.Fatal("metadata lookup did not recover")
	}
}

func TestWebhookGroupInfoCacheDropsSnapshotInvalidatedDuringFetch(t *testing.T) {
	var c webhookGroupInfoCache
	jid := types.NewJID("123456", types.GroupServer)
	started, release := make(chan struct{}), make(chan struct{})
	result := make(chan *types.GroupInfo, 1)
	go func() {
		result <- c.get(context.Background(), jid, func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
			close(started)
			<-release
			return &types.GroupInfo{JID: jid}, nil
		})
	}()
	<-started
	c.invalidate(jid)
	newInfo := c.get(context.Background(), jid, func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		return &types.GroupInfo{JID: jid}, nil
	})
	close(release)
	if <-result != nil || c.get(context.Background(), jid, nil) != newInfo {
		t.Fatal("stale snapshot escaped invalidation or overwrote newer metadata")
	}
}

func TestWebhookGroupInfoCacheCoalescesConcurrentMessages(t *testing.T) {
	const messages = 100
	var c webhookGroupInfoCache
	var calls atomic.Int32
	var ready sync.WaitGroup
	jid := types.NewJID("123456", types.GroupServer)
	info := &types.GroupInfo{JID: jid}
	started, release := make(chan struct{}), make(chan struct{})
	fetch := func(_ context.Context, _ types.JID) (*types.GroupInfo, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return info, nil
	}

	results := make(chan *types.GroupInfo, messages)
	ready.Add(messages)
	for range messages {
		go func() {
			ready.Done()
			results <- c.get(context.Background(), jid, fetch)
		}()
	}
	ready.Wait()
	<-started
	close(release)
	for range messages {
		if <-results != info {
			t.Fatal("a concurrent message did not receive the shared snapshot")
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("%d messages made %d metadata requests, expected one", messages, calls.Load())
	}
	t.Logf("%d concurrent messages shared %d metadata request", messages, calls.Load())
}

func TestWebhookGroupInfoCacheDoesNotDropMetadataAtCapacity(t *testing.T) {
	var c webhookGroupInfoCache
	fetch := func(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
		return &types.GroupInfo{JID: jid}, nil
	}
	for group := 1; group <= webhookGroupInfoCapacity+1; group++ {
		jid := types.NewJID(strconv.Itoa(group), types.GroupServer)
		if info := c.get(context.Background(), jid, fetch); info == nil || info.JID != jid {
			t.Fatalf("group %v did not receive metadata at capacity", jid)
		}
	}
	if len(c.entries) != webhookGroupInfoCapacity {
		t.Fatalf("cache reached %d entries, expected %d", len(c.entries), webhookGroupInfoCapacity)
	}
}
