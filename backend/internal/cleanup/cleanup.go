// Package cleanup runs the periodic housekeeping: expired messages and files, uploads never posted,
// stray files on disk, empty topics (if set), old sessions, activity and logs, and the guard's memory.
package cleanup

import (
	"context"
	"log/slog"
	"time"

	"github.com/somik123/quick-share/backend/internal/config"
	"github.com/somik123/quick-share/backend/internal/guard"
	"github.com/somik123/quick-share/backend/internal/live"
	"github.com/somik123/quick-share/backend/internal/logs"
	"github.com/somik123/quick-share/backend/internal/store"
)

type Cleaner struct {
	Cfg   *config.Live
	Store *store.Store
	Guard *guard.Guard
	Hub   *live.Hub
	Log   *slog.Logger
	Now   func() time.Time

	lastSweep time.Time
}

// Run calls RunOnce every CLEANUP_INTERVAL_MINUTES (read again each round, so a change on the
// Settings page applies from the next round) until ctx ends.
func (c *Cleaner) Run(ctx context.Context) {
	for {
		c.RunOnce()
		t := time.NewTimer(time.Duration(c.Cfg.Get().CleanupIntervalMinutes) * time.Minute)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// RunOnce does one round of housekeeping.
func (c *Cleaner) RunOnce() {
	removed := 0
	for {
		ids, err := c.Store.ExpiredMessageIDs(500)
		if err != nil {
			c.Log.Error("cleanup: list expired messages", "err", err)
			break
		}
		if len(ids) == 0 {
			break
		}
		byTopic, err := c.Store.DeleteMessages(ids)
		if err != nil {
			c.Log.Error("cleanup: delete expired messages", "err", err)
			break
		}
		for topic, list := range byTopic {
			c.Hub.Publish(topic, live.Event{Type: "deleted", IDs: list})
		}
		removed += len(ids)
	}

	files := 0
	for {
		ids, err := c.Store.ExpiredFileIDs(500)
		if err != nil {
			c.Log.Error("cleanup: list expired files", "err", err)
			break
		}
		if len(ids) == 0 {
			break
		}
		topics, err := c.Store.DeleteFiles(ids)
		if err != nil {
			c.Log.Error("cleanup: delete expired files", "err", err)
			break
		}
		for _, t := range topics {
			c.Hub.Publish(t, live.Event{Type: "changed"})
		}
		files += len(ids)
	}

	now := c.Now()
	if now.Sub(c.lastSweep) >= time.Hour {
		c.lastSweep = now
		if n, err := c.Store.SweepDisk(time.Hour); err != nil {
			c.Log.Error("cleanup: disk sweep", "err", err)
		} else if n > 0 {
			c.Log.Info("cleanup: removed stray files from disk", "count", n)
		}
		cfg := c.Cfg.Get()
		logs.Prune(cfg.LogDir, cfg.LogRetentionDays, cfg.TimeZone, now)
	}

	empty := int64(0)
	if days := c.Cfg.Get().EmptyTopicDeleteDays; days > 0 {
		n, err := c.Store.DeleteEmptyTopics(now.AddDate(0, 0, -days).Unix())
		if err != nil {
			c.Log.Error("cleanup: delete empty topics", "err", err)
		}
		empty = n
	}
	if err := c.Store.Housekeeping(); err != nil {
		c.Log.Error("cleanup: housekeeping", "err", err)
	}
	c.Guard.Prune()

	if removed > 0 || files > 0 || empty > 0 {
		c.Log.Info("cleanup", "expired_messages", removed, "expired_files", files, "empty_topics", empty)
	}
}
