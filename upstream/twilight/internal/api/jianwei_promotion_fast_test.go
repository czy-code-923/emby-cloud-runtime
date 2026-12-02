package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiPromotionFiveSecondSchedulerBoundary(t *testing.T) {
	now := time.Unix(1800000000, 0)
	spec := map[string]any{"type": "interval", "seconds": 5}
	snap := store.SchedulerRunSnapshot{HasLatestAuto: true, LatestAuto: store.SchedulerRun{StartedAt: now.Unix() - 5, Status: "success"}}
	if !schedulerJobDueFromSnapshot(spec, now, snap, "promotion_rotation") || schedulerNextRunAtFromSnapshot(spec, now, snap, "promotion_rotation") != now.Unix() {
		t.Fatal("promotion interval silently clamped above five seconds")
	}
	if schedulerJobDueFromSnapshot(spec, now.Add(-time.Second), snap, "promotion_rotation") {
		t.Fatal("promotion executed before its interval")
	}
	for _, job := range []string{"retention_watch", "telegram_chat_health", "cleanup_sessions", ""} {
		if schedulerJobDueFromSnapshot(spec, now, snap, job) || schedulerNextRunAtFromSnapshot(spec, now, snap, job) != snap.LatestAuto.StartedAt+30 {
			t.Fatal("fast promotions changed another task's minimum", job)
		}
	}
}

func TestJianweiPromotionFloodWaitPreservesPinAndIsShared(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	a.cfg().SchedulerEnabled = true
	a.cfg().SchedulerTickIntervalSeconds = 30
	var sends, edits int
	flood := false
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "getMe"):
			w.Write([]byte(`{"ok":true,"result":{"id":42,"is_bot":true,"username":"fixture_bot"}}`))
		case strings.HasSuffix(r.URL.Path, "sendPhoto"):
			sends++
			w.Write([]byte(`{"ok":true,"result":{"message_id":82}}`))
		case strings.HasSuffix(r.URL.Path, "editMessageMedia"):
			edits++
			if flood {
				w.WriteHeader(429)
				w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":37}}`))
			} else {
				w.Write([]byte(`{"ok":true,"result":{"message_id":82}}`))
			}
		default:
			w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	settings := store.PromotionSettings{Enabled: true, ShowLink: true, Interval: 8, BotInterval: 5, Items: []store.Promotion{{ID: "a", Enabled: true, Text: "A", Image: "https://example.test/a.jpg"}, {ID: "b", Enabled: true, Text: "B", Image: "https://example.test/b.jpg"}}}
	if err := a.store().SavePromotions(settings); err != nil {
		t.Fatal(err)
	}
	u, err := a.store().CreateUser(store.User{Username: "fast-promo", Active: true, TelegramID: 90028})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = a.syncMemberPromotionAt(ctx, u, false, 0); err != nil {
		t.Fatal(err)
	}
	if a.schedulerPollSeconds() != 1 {
		t.Fatal("polling cannot resolve a five-second schedule")
	}
	held, _ := a.store().User(u.UID)
	if held.TelegramPromotionHoldUntil < time.Now().Unix()+14 {
		t.Fatal("manual selection moved away too quickly")
	}
	revision := a.store().Promotions().Revision
	flood = true
	if err = a.syncMemberPromotionAt(ctx, u, false, 1); err == nil {
		t.Fatal("flood wait was hidden")
	}
	after, _ := a.store().User(u.UID)
	if sends != 1 || edits != 1 || after.TelegramPromotionID != held.TelegramPromotionID || after.TelegramPromotionHash != held.TelegramPromotionHash || a.store().PromotionRetryAt() < time.Now().Unix()+37 || a.store().Promotions().Revision != revision {
		t.Fatal("rate limit recreated a pin, altered configuration or lost retry delay", sends, edits)
	}
	if err = a.syncMemberPromotion(ctx, u, false); err != nil || edits != 1 {
		t.Fatal("promotion ignored active backoff", err, edits)
	}
	// Reopen through the same PostgreSQL state to prove other worker processes
	// observe the cooldown, rather than relying on an in-memory sleep/map.
	second, err := store.OpenPostgres(ctx, os.Getenv("TWILIGHT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.PromotionRetryAt() != a.store().PromotionRetryAt() {
		t.Fatal("another worker did not observe persisted cooldown")
	}
	settings = a.store().Promotions()
	settings.Enabled = false
	if err = a.store().SavePromotions(settings); err != nil {
		t.Fatal(err)
	}
	if err = a.syncMemberPromotion(ctx, u, false); err != nil {
		t.Fatal(err)
	}
	after, _ = a.store().User(u.UID)
	if after.TelegramPromotionID != 0 || a.schedulerPollSeconds() != 10 {
		t.Fatal("cooldown blocked off switch or left fast polling on")
	}
}
