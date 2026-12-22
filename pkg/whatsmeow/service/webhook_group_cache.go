package whatsmeow_service

import (
	"context"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"
)

const (
	webhookGroupInfoTTL      = 30 * time.Second
	webhookGroupInfoTimeout  = 5 * time.Second
	webhookGroupInfoCapacity = 64
)

type webhookGroupInfoEntry struct {
	info    *types.GroupInfo
	expires time.Time
	ready   chan struct{}
}

// Each live client has its own cache so different instances never share group
// metadata. Failed lookups are not cached and a membership event invalidates
// even a lookup that is still in progress.
type webhookGroupInfoCache struct {
	mu      sync.Mutex
	entries map[types.JID]*webhookGroupInfoEntry
}

func (c *webhookGroupInfoCache) get(ctx context.Context, jid types.JID, fetch func(context.Context, types.JID) (*types.GroupInfo, error)) *types.GroupInfo {
	c.mu.Lock()
	entry := c.entries[jid]
	if entry != nil && entry.ready != nil {
		ready := entry.ready
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-ready:
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.entries[jid] == entry && time.Now().Before(entry.expires) {
			return entry.info
		}
		return nil
	}
	if entry != nil && time.Now().Before(entry.expires) {
		c.mu.Unlock()
		return entry.info
	}
	if c.entries == nil {
		c.entries = make(map[types.JID]*webhookGroupInfoEntry)
	}
	var oldestGroup types.JID
	var oldest *webhookGroupInfoEntry
	for group, cached := range c.entries {
		if cached.ready != nil {
			continue
		}
		if !time.Now().Before(cached.expires) {
			delete(c.entries, group)
		} else if oldest == nil || cached.expires.Before(oldest.expires) {
			oldestGroup, oldest = group, cached
		}
	}
	if len(c.entries) >= webhookGroupInfoCapacity {
		if oldest == nil {
			// All entries are in flight. Keep the metadata response contract
			// without expanding the cache for this new group.
			c.mu.Unlock()
			info, err := fetch(ctx, jid)
			if err != nil {
				return nil
			}
			return info
		}
		delete(c.entries, oldestGroup)
	}
	entry = &webhookGroupInfoEntry{ready: make(chan struct{})}
	c.entries[jid] = entry
	c.mu.Unlock()

	info, err := fetch(ctx, jid)
	c.mu.Lock()
	defer c.mu.Unlock()
	close(entry.ready)
	entry.ready = nil
	if c.entries[jid] != entry {
		// GroupInfo/JoinedGroup arrived while this snapshot was being obtained.
		return nil
	}
	if err != nil || info == nil {
		delete(c.entries, jid)
		return nil
	}
	entry.info = info
	entry.expires = time.Now().Add(webhookGroupInfoTTL)
	return info
}

func (c *webhookGroupInfoCache) invalidate(jid types.JID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, jid)
}

func (mycli *MyClient) groupInfoForWebhook(jid types.JID) *types.GroupInfo {
	ctx, cancel := context.WithTimeout(context.Background(), webhookGroupInfoTimeout)
	defer cancel()
	return mycli.webhookGroupInfo.get(ctx, jid, mycli.WAClient.GetGroupInfo)
}

// Regular messages carry group metadata with the participant count; complete
// snapshots remain available from group APIs and membership events.
func groupDataForWebhook(info *types.GroupInfo, includeParticipants bool) interface{} {
	if includeParticipants {
		return info
	}
	summary := *info
	if summary.ParticipantCount == 0 {
		summary.ParticipantCount = len(info.Participants)
	}
	return struct {
		*types.GroupInfo
		Participants []types.GroupParticipant `json:"Participants,omitempty"`
	}{GroupInfo: &summary}
}
