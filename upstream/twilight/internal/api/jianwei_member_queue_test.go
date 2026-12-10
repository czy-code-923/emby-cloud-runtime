package api

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemberQueueBoundsConcurrencyAndCoalescesClicks(t *testing.T) {
	q := &memberWorkQueue{}
	gate := make(chan struct{})
	var active, peak, calls atomic.Int32
	run := func(ctx context.Context) *memberReply {
		n := active.Add(1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		calls.Add(1)
		<-gate
		active.Add(-1)
		return &memberReply{header: make(http.Header), status: 200}
	}
	works := make([]*memberWork, 20)
	for i := range works {
		works[i], _ = q.submit(context.Background(), int64(i+1), memberWorkKey(int64(i+1), "register", []byte("same")), run)
	}
	duplicate, created := q.submit(context.Background(), 1, works[0].key, run)
	if created || duplicate != works[0] {
		t.Fatal("duplicate click created another operation")
	}
	other, created := q.submit(context.Background(), 1, "changed-payload", run)
	if created || other != works[0] {
		t.Fatal("same user queued a second simultaneous mutation")
	}
	close(gate)
	for _, w := range works {
		select {
		case <-w.done:
		case <-time.After(3 * time.Second):
			t.Fatal("queue did not drain")
		}
	}
	if peak.Load() > 2 || calls.Load() != 20 {
		t.Fatalf("peak %d calls %d", peak.Load(), calls.Load())
	}
	receipt, created := q.submit(context.Background(), 1, works[0].key, run)
	if !created || receipt == works[0] {
		t.Fatal("finished request must recheck current entitlement rather than replay stale success")
	}
	<-receipt.done
}

func TestMemberQueueCancelledPendingWorkDoesNotExecute(t *testing.T) {
	q := &memberWorkQueue{}
	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	run := func(context.Context) *memberReply {
		started <- struct{}{}
		<-gate
		return &memberReply{header: make(http.Header), status: 200}
	}
	first, _ := q.submit(context.Background(), 1, "first", run)
	second, _ := q.submit(context.Background(), 2, "second", run)
	<-started
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	var called atomic.Bool
	third, _ := q.submit(ctx, 3, "third", func(context.Context) *memberReply { called.Store(true); return nil })
	cancel()
	close(gate)
	var wg sync.WaitGroup
	for _, w := range []*memberWork{first, second, third} {
		wg.Add(1)
		go func(w *memberWork) { defer wg.Done(); <-w.done }(w)
	}
	wg.Wait()
	if called.Load() || third.reply.status != 503 {
		t.Fatal("cancelled request executed")
	}
}

func TestMediaSessionCountsAgreeAcrossEntryPoints(t *testing.T) {
	now := time.Now().Unix()
	at := time.Unix(now, 0).UTC().Format(time.RFC3339)
	row := func(uid, device string, paused bool) map[string]any {
		return map[string]any{"UserId": uid, "DeviceId": device, "LastActivityDate": at, "NowPlayingItem": map[string]any{"Id": "media"}, "PlayState": map[string]any{"IsPaused": paused}}
	}
	rows := []map[string]any{row("u1", "a", false), row("u1", "b", false), row("u1", "a", false), row("u2", "c", true), {"UserId": "u3", "LastActivityDate": at}}
	counts := mediaSessionCounts(rows, now)
	if counts["online_users"] != 3 || counts["watching_users"] != 1 || counts["playing_sessions"] != 2 || counts["paused_sessions"] != 1 || countEmbyPlayingSessions(rows) != 2 {
		t.Fatalf("inconsistent counts: %v", counts)
	}
}
