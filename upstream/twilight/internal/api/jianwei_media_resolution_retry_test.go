package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestJianweiMediaResolutionRetriesOnlyProvenPendingCopyAndKeepsSubject(t *testing.T) {
	for _, tc := range []struct {
		status      int
		hint, delay string
		allow       bool
		calls       int
	}{
		{429, "1", "1", true, 2}, {429, "", "1", true, 1}, {429, "1", "1", false, 1},
		{403, "1", "1", true, 1}, {503, "1", "1", true, 1}, {429, "1", "60", true, 1},
	} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if string(body) != "same-validated-subject" || r.Header.Get("X-JW-Resolver") != "private-fixture" {
				t.Error("changed playback subject or resolver secret")
			}
			if calls.Add(1) == 1 {
				w.Header().Set("X-JW-Replica-Pending", tc.hint)
				w.Header().Set("Retry-After", tc.delay)
				w.WriteHeader(tc.status)
				return
			}
			w.WriteHeader(200)
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		resp, err := requestMediaResolution(ctx, server.Client(), server.URL, "private-fixture", []byte("same-validated-subject"), tc.allow)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		cancel()
		server.Close()
		if int(calls.Load()) != tc.calls {
			t.Fatalf("unexpected retries: %+v, %d", tc, calls.Load())
		}
	}
}

func TestJianweiMediaResolutionRetryIsOnceAndHonorsCancellation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-JW-Replica-Pending", "1")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := requestMediaResolution(ctx, server.Client(), server.URL, "fixture", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 || calls.Load() != 2 {
		t.Fatal("unbounded retry or fabricated success")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	start := time.Now()
	_, err = requestMediaResolution(ctx2, server.Client(), server.URL, "fixture", nil, true)
	if err == nil || time.Since(start) > time.Second {
		t.Fatal("client cancellation did not end retry")
	}
}
