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
	Cfg   *config.Config
	Store *store.Store
	Guard *guard.Guard
	Hub   *live.Hub
	Log   *slog.Logger
	Now   func() time.Time

	lastSweep time.Time
}

// Run calls RunOnce every CLEANUP_INTERVAL_MINUTES until ctx ends.
func (c *Cleaner) Run(ctx context.Context) {
	c.RunOnce()
	t := time.NewTicker(time.Duration(c.Cfg.CleanupIntervalMinutes) * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.RunOnce()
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
		logs.Prune(c.Cfg.LogDir, c.Cfg.LogRetentionDays, c.Cfg.TimeZone, now)
	}

	empty := int64(0)
	if c.Cfg.EmptyTopicDeleteDays > 0 {
		n, err := c.Store.DeleteEmptyTopics(now.AddDate(0, 0, -c.Cfg.EmptyTopicDeleteDays).Unix())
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
