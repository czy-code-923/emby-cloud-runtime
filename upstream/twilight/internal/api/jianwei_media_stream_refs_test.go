package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestJianweiStreamReferencePreservesSubjectPathSourceAndHost(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("fixture-stream-secret", 3)
	uri, _ := url.Parse("/Users/user/Items/66")
	r := httptest.NewRequest("GET", uri.String(), nil)
	r.Header.Set("X-JW-Host", "ordinary.example")
	r.Header.Set("X-Emby-Token", "private-fixture-native-token")
	r.Header.Set("X-Emby-Device-Id", "phone")
	source := map[string]any{"Id": "native-source", "Container": "mkv", "Path": "http://jianwei-scheduler:8090/internal/source/id/file.mkv?sig=private-source-signature", "ProbePath": "private-probe"}
	item := map[string]any{"Id": "66", "Type": "Episode", "UserData": map[string]any{"IsFavorite": true}, "MediaSources": []any{source}}
	a.projectCompanionStreamPaths(r, uri, item, "")
	public := asString(source["Path"])
	if !strings.HasPrefix(public, "https://ordinary.example/Videos/66/stream.mkv?") || strings.Contains(public, "private-fixture") || strings.Contains(public, "private-source") || source["ProbePath"] != nil || !item["UserData"].(map[string]any)["IsFavorite"].(bool) {
		t.Fatal("private path leaked or native state changed")
	}
	for _, tc := range []struct {
		kind, host, path, device, source string
		allowed                          bool
	}{
		{"GET", "ordinary.example", "/Videos/66/stream.mkv", "", "native-source", true},
		{"HEAD", "ordinary.example", "/emby/Videos/66/stream.mkv", "phone", "native-source", true},
		{"GET", "exclusive.example", "/Videos/66/stream.mkv", "", "native-source", false},
		{"GET", "ordinary.example", "/Videos/67/stream.mkv", "", "native-source", false},
		{"GET", "ordinary.example", "/Videos/66/stream.mkv", "spoofed", "native-source", false},
		{"GET", "ordinary.example", "/Videos/66/stream.mkv", "", "other-source", false},
		{"POST", "ordinary.example", "/Videos/66/stream.mkv", "", "native-source", false},
	} {
		target, _ := url.Parse(public)
		q := target.Query()
		q.Set("MediaSourceId", tc.source)
		target.Path = tc.path
		target.RawQuery = q.Encode()
		req := httptest.NewRequest(tc.kind, target.RequestURI(), nil)
		req.Header.Set("X-JW-Host", tc.host)
		req.Header.Set("X-Emby-Device-Id", tc.device)
		err := a.restoreStreamReference(req, target)
		if (err == nil) != tc.allowed {
			t.Fatal("reference boundary", tc, err)
		}
		if tc.allowed && req.Header.Get("X-Emby-Token") != "private-fixture-native-token" {
			t.Fatal("subject not restored")
		}
	}
}

func TestJianweiManagedCloudFailureNeverFallsBackToEmbyByteProxy(t *testing.T) {
	a := newTestApp(t)
	managed := true
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := "/media/local.mkv"
		if managed {
			path = "http://jianwei-scheduler:8090/internal/source/fixture/movie.mkv?sig=private"
		}
		json.NewEncoder(w).Encode(map[string]any{"Id": "66", "MediaSources": []any{map[string]any{"Id": "native-source", "Path": path}}})
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "2"); w.WriteHeader(503) }))
	defer resolver.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
	uri, _ := url.Parse("/Videos/66/original.mkv?MediaSourceId=native-source")
	r := httptest.NewRequest("GET", uri.String(), nil)
	r.Header.Set("X-Emby-Token", "fixture-token")
	out := httptest.NewRecorder()
	if !a.tryMediaResolver(out, r, uri, "user") || out.Code != 503 {
		t.Fatal("cloud failure bypassed account pool", out.Code)
	}
	if out.Header().Get("Retry-After") != "2" {
		t.Fatal("slow resolution lost its short retry interval")
	}
	managed = false
	out = httptest.NewRecorder()
	if a.tryMediaResolver(out, r, uri, "user") {
		t.Fatal("native local media lost its original path")
	}
}

func TestJianweiCloudHeadCompatibilityNeverTransfersMediaBytes(t *testing.T) {
	a := newTestApp(t)
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Id": "66", "MediaSources": []any{map[string]any{"Path": "http://jianwei-scheduler:8090/internal/source/fixture/file.mkv?sig=private"}}})
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"mode": "metadata", "size": 3852901, "content_type": "video/mp4"})
	}))
	defer resolver.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
	uri, _ := url.Parse("/Videos/66/original.mkv")
	req := httptest.NewRequest(http.MethodHead, uri.String(), nil)
	req.Header.Set("X-Emby-Token", "fixture-token")
	out := httptest.NewRecorder()
	if !a.tryMediaResolver(out, req, uri, "user") || out.Code != 200 || out.Header().Get("Content-Length") != "3852901" || out.Body.Len() != 0 {
		t.Fatal("HEAD metadata compatibility failed", out.Code, out.Header(), out.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, uri.String(), nil)
	out = httptest.NewRecorder()
	if !a.tryMediaResolver(out, req, uri, "user") || out.Code != 503 {
		t.Fatal("metadata response must never satisfy video GET", out.Code)
	}
}

func TestJianweiMediaResolverRetryAfterKeepsShortBoundedWait(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{{"2", "2"}, {"30", "30"}, {"", "10"}, {"0", "10"}, {"-1", "10"}, {"600", "10"}, {"not-a-number", "10"}} {
		if got := mediaResolverRetryAfter(tc.raw); got != tc.want {
			t.Fatalf("retry delay %q: got %q want %q", tc.raw, got, tc.want)
		}
	}
	a := newTestApp(t)
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Id": "66", "Path": "http://jianwei-scheduler:8090/internal/source/fixture/file.mkv?sig=private"})
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer resolver.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
	uri, _ := url.Parse("/Videos/66/original.mkv")
	req := httptest.NewRequest(http.MethodGet, uri.String(), nil)
	req.Header.Set("X-Emby-Token", "fixture-token")
	out := httptest.NewRecorder()
	if !a.tryMediaResolver(out, req, uri, "user") || out.Code != 429 || out.Header().Get("Retry-After") != "2" {
		t.Fatal("foreground wait was replaced or fell back to byte proxy", out.Code, out.Header())
	}
}

func TestJianweiAudioCloudReferenceUsesTheSameSubjectAndResolver(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("fixture-audio-secret", 3)
	uri, _ := url.Parse("/Users/user/Items/66")
	req := httptest.NewRequest("GET", uri.String(), nil)
	req.Header.Set("X-JW-Host", "ordinary.example")
	req.Header.Set("X-Emby-Token", "fixture-audio-token")
	source := map[string]any{"Id": "native-source", "Container": "mp3", "Path": "http://jianwei-scheduler:8090/internal/source/fixture/song.mp3?sig=private"}
	a.projectCompanionStreamPaths(req, uri, map[string]any{"Id": "66", "Type": "Audio", "MediaSources": []any{source}}, "")
	u, _ := url.Parse(asString(source["Path"]))
	if u.Path != "/Audio/66/stream.mp3" || mediaDirectItem(u) != "66" {
		t.Fatal("music bypassed managed audio route")
	}
	r := httptest.NewRequest("GET", u.RequestURI(), nil)
	r.Header.Set("X-JW-Host", "ordinary.example")
	if err := a.restoreStreamReference(r, u); err != nil || r.Header.Get("X-Emby-Token") != "fixture-audio-token" {
		t.Fatal("music reference lost the existing user subject", err)
	}
	for _, path := range []string{"/Audio/66/master.m3u8", "/Audio/66/stream.m3u8", "/Audio/66/stream.mp3/extra", "/Audio/invalid!id/stream.mp3"} {
		target, _ := url.Parse(path)
		if mediaDirectItem(target) != "" {
			t.Fatal("audio route whitelist accepted", path)
		}
	}
	for _, path := range []string{"/Audio/66/universal", "/emby/audio/66/universal?AudioCodec=mp3&MaxStreamingBitrate=128000"} {
		target, _ := url.Parse(path)
		if mediaDirectItem(target) != "66" {
			t.Fatal("universal audio did not use the guarded original-file resolver")
		}
	}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Id": "66", "Type": "Audio", "MediaSources": []any{map[string]any{"Id": "native-source", "Path": "http://jianwei-scheduler:8090/internal/source/fixture/song.mp3?sig=private"}}})
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer resolver.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
	out := httptest.NewRecorder()
	if !a.tryMediaResolver(out, r, u, "user") || out.Code != 503 {
		t.Fatal("managed music failure bypassed the account pool", out.Code)
	}
	uri, _ = url.Parse("/Audio/66/universal?AudioCodec=mp3")
	out = httptest.NewRecorder()
	if !a.tryMediaResolver(out, r, uri, "user") || out.Code != 503 {
		t.Fatal("universal audio fell back to native byte proxy")
	}
}
