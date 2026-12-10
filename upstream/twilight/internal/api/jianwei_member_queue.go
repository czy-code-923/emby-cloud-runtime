package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Only authenticated redemption/Emby creation enters this bounded FIFO. It is
// admission control, not a replacement for transactional code/stock checks.
// Passwords remain in memory only; duplicate submissions share one execution.
type memberWork struct {
	key      string
	uid      int64
	ctx      context.Context
	run      func(context.Context) *memberReply
	done     chan struct{}
	reply    *memberReply
	finished time.Time
}
type memberWorkQueue struct {
	mu      sync.Mutex
	jobs    chan *memberWork
	entries map[string]*memberWork
	active  map[int64]*memberWork
}
type memberQueueContext struct{}
type memberBotContext struct{}

func (q *memberWorkQueue) submit(ctx context.Context, uid int64, key string, run func(context.Context) *memberReply) (*memberWork, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.jobs == nil {
		q.jobs = make(chan *memberWork, 128)
		q.entries = map[string]*memberWork{}
		q.active = map[int64]*memberWork{}
		for i := 0; i < 2; i++ {
			go q.worker()
		}
	}
	if old := q.entries[key]; old != nil {
		return old, false
	}
	// Another payload for this member must finish first. Never enqueue a second
	// password or another renewal while the previous outcome is unknown.
	if old := q.active[uid]; old != nil {
		return old, false
	}
	if len(q.jobs) >= cap(q.jobs) || len(q.entries) >= 512 {
		return nil, false
	}
	work := &memberWork{key: key, uid: uid, ctx: ctx, run: run, done: make(chan struct{})}
	q.entries[key] = work
	q.active[uid] = work
	q.jobs <- work
	return work, true
}
func (q *memberWorkQueue) worker() {
	for work := range q.jobs {
		func() {
			defer func() {
				if recover() != nil {
					work.reply = &memberReply{header: make(http.Header), status: 503}
					fail(work.reply, 503, "操作未完成，请刷新账户核对状态；不要重复兑换")
				}
			}()
			if work.ctx.Err() != nil {
				work.reply = &memberReply{header: make(http.Header), status: 503}
				fail(work.reply, 503, "排队已取消，未执行操作")
				return
			}
			ctx, cancel := context.WithTimeout(context.WithValue(context.WithoutCancel(work.ctx), memberQueueContext{}, true), 40*time.Second)
			defer cancel()
			work.reply = work.run(ctx)
		}()
		q.mu.Lock()
		work.finished = time.Now()
		delete(q.active, work.uid)
		delete(q.entries, work.key)
		work.run = nil
		work.ctx = nil
		close(work.done)
		q.mu.Unlock()
	}
}
func memberWorkKey(uid int64, operation string, raw []byte) string {
	sum := sha256.Sum256(raw)
	return strconv.FormatInt(uid, 10) + ":" + operation + ":" + hex.EncodeToString(sum[:])
}
func (a *App) queueMemberHTTP(w http.ResponseWriter, r *http.Request, p Params, operation string, next HandlerFunc) {
	if r.Context().Value(memberQueueContext{}) == true {
		next(w, r, p)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	if err != nil || len(raw) > 8192 {
		fail(w, 400, "操作内容过长")
		return
	}
	uid := current(r).User.UID
	if uid <= 0 {
		fail(w, 401, "请先登录")
		return
	}
	if !a.allowRate(r.Context(), rateKey("member-queue:", uid), 60, time.Minute) {
		w.Header().Set("Retry-After", "5")
		failWithCodeData(w, 429, ErrRateLimited, "重复提交过于频繁，原操作仍按队列处理", map[string]any{"retry_after_seconds": 5})
		return
	}
	key := memberWorkKey(uid, operation, raw)
	work, _ := a.memberWork.submit(r.Context(), uid, key, func(ctx context.Context) *memberReply {
		request := r.Clone(ctx)
		request.Body = io.NopCloser(bytes.NewReader(raw))
		reply := &memberReply{header: make(http.Header)}
		if a.store().Refresh() != nil {
			fail(reply, 503, "账户状态暂不可用，未执行操作")
			return reply
		}
		user, found := a.store().User(uid)
		if !found || !user.Active {
			fail(reply, 403, "账户不可用，未执行操作")
			return reply
		}
		request = request.WithContext(context.WithValue(ctx, principalKey, principal{User: user}))
		next(reply, request, p)
		return reply
	})
	if work == nil {
		w.Header().Set("Retry-After", "5")
		failWithCodeData(w, 429, ErrRateLimited, "开通队列繁忙，请5秒后再试；未消费卡码", map[string]any{"retry_after_seconds": 5})
		return
	}
	if work.key != key {
		w.Header().Set("Retry-After", "3")
		failWithCodeData(w, 409, ErrConflict, "你已有一项开通或兑换正在排队，请等待原操作结果", map[string]any{"retry_after_seconds": 3})
		return
	}
	select {
	case <-work.done:
		for k, v := range work.reply.header {
			w.Header()[k] = v
		}
		status := work.reply.status
		if status == 0 {
			status = 200
		}
		w.WriteHeader(status)
		_, _ = w.Write(work.reply.body.Bytes())
	case <-r.Context().Done():
		// A running transaction retains its bounded completion receipt. A queued
		// cancelled request is checked before effects. No blind background replay.
		return
	}
}

func (a *App) queueMemberBot(ctx context.Context, uid int64, key string, run func(context.Context)) (*memberWork, bool) {
	return a.memberWork.submit(context.WithoutCancel(ctx), uid, key, func(jobContext context.Context) *memberReply {
		run(jobContext)
		return &memberReply{header: make(http.Header), status: 200}
	})
}
