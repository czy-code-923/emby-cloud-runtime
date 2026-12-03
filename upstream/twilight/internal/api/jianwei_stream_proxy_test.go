package api

import (
	"bytes"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/security"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJianweiStreamProxyRelaysRangeAndHeadWithoutLeakingCredentials(t *testing.T) {
	a := newTestApp(t)
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("s", 40))
	for _, method := range []string{"GET", "HEAD"} {
		gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/internal/proxy" || r.Header.Get("X-JW-Resolver") != strings.Repeat("s", 40) {
				t.Error("untrusted private relay")
			}
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["range"] != "bytes=3-3" || body["method"] != method || body["ua"] != "FixturePlayer" {
				t.Error("request constraints lost", body)
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Range", "bytes 3-3/10")
			w.Header().Set("Set-Cookie", "must-not-leak")
			if method == "HEAD" {
				w.Header().Set("X-JW-Source-Length", "1")
			}
			w.WriteHeader(206)
			if method == "GET" {
				_, _ = w.Write([]byte("d"))
			}
		}))
		uri, _ := url.Parse("/Videos/66/original.mp4")
		r := httptest.NewRequest(method, uri.String(), nil)
		r.Header.Set("Range", "bytes=3-3")
		r.Header.Set("User-Agent", "FixturePlayer")
		out := httptest.NewRecorder()
		a.serveManagedStreamProxy(out, r, gateway.URL+"/internal/resolve", strings.Repeat("t", 50), "user", uri)
		gateway.Close()
		if out.Code != 206 || out.Header().Get("Content-Range") != "bytes 3-3/10" || out.Header().Get("Set-Cookie") != "" || out.Header().Get("X-JW-Delivery") != "cloud-proxy" {
			t.Fatal("relay response failed", out.Code, out.Header())
		}
		if method == "GET" && out.Body.String() != "d" {
			t.Fatal("unexpected byte stream")
		}
		if method == "HEAD" && (out.Body.Len() != 0 || out.Header().Get("Content-Length") != "1") {
			t.Fatal("HEAD semantics lost")
		}
	}
}

func TestJianweiPlaybackPolicyPasswordRotationAndNativeSync(t *testing.T) {
	a := newTestApp(t)
	writes := 0
	policy := map[string]any{"IsAdministrator": true, "EnableVideoPlaybackTranscoding": false, "EnableAudioPlaybackTranscoding": false, "EnablePlaybackRemuxing": false}
	encoding := map[string]any{"EnableHardwareEncoding": false}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Configuration/encoding":
			if r.Method == "POST" {
				writes++
				_ = json.NewDecoder(r.Body).Decode(&encoding)
				w.WriteHeader(204)
			} else {
				_ = json.NewEncoder(w).Encode(encoding)
			}
		case "/Encoding/CodecInformation/Video":
			_ = json.NewEncoder(w).Encode([]any{})
		case "/Users":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"Id": "native", "Policy": policy}})
		case "/Users/native/Policy":
			writes++
			_ = json.NewDecoder(r.Body).Decode(&policy)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	a.cfg().EmbyToken = "fixture-native"
	file := filepath.Join(t.TempDir(), "config.toml")
	a.cfg().ConfigFile = file
	if e := os.WriteFile(file, []byte("[Emby]\nemby_url = \""+native.URL+"\"\nemby_token = \"fixture-native\"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	hash, _ := security.HashPassword("current-pass")
	u, e := a.store().CreateUser(store.User{Username: "playback-policy-admin", PasswordHash: hash, Role: store.RoleAdmin, Active: true})
	if e != nil {
		t.Fatal(e)
	}
	_, e = a.store().CreateAPIKey(store.APIKey{UID: u.UID, Name: "fixture", Hash: hashAPIKey("playback-worker"), Permissions: []string{apiKeyPermissionMediaSync}, ExpiredAt: time.Now().Add(time.Hour).Unix()})
	if e != nil {
		t.Fatal(e)
	}
	call := func(method string, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/v2/integrations/media-playback-policy", bytes.NewReader(raw))
		r.Header.Set("X-API-Key", "playback-worker")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	read := func() map[string]any {
		w := call("GET", nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out["data"].(map[string]any)
	}
	info := read()
	body := map[string]any{"video": true, "audio": true, "remux": true, "hardware": false, "password": "wrong", "revision": info["revision"]}
	if w := call("PUT", body); w.Code != 403 || writes != 0 {
		t.Fatal("password guard failed", w.Code, w.Body)
	}
	body["password"] = "current-pass"
	if w := call("PUT", body); w.Code != 200 {
		t.Fatal("native sync failed", w.Code, w.Body)
	}
	if policy["IsAdministrator"] != true || policy["EnableVideoPlaybackTranscoding"] != true || policy["EnableAudioPlaybackTranscoding"] != true || policy["EnablePlaybackRemuxing"] != true || !a.cfg().MediaVideoTranscoding {
		t.Fatal("settings not synchronized", policy)
	}
	hash, _ = security.HashPassword("rotated-pass")
	_, _ = a.store().UpdateUser(u.UID, func(n *store.User) error { n.PasswordHash = hash; return nil })
	body["revision"] = read()["revision"]
	if w := call("PUT", body); w.Code != 403 {
		t.Fatal("old password remained valid", w.Code)
	}
	body["password"] = "rotated-pass"
	body["hardware"] = true
	before := writes
	if w := call("PUT", body); w.Code != 409 || writes != before {
		t.Fatal("unsupported hardware allowed", w.Code, w.Body)
	}
	body["hardware"] = false
	body["video"] = false
	body["audio"] = false
	body["remux"] = false
	if w := call("PUT", body); w.Code != 200 || policy["EnableVideoPlaybackTranscoding"] != false {
		t.Fatal("disable failed", w.Code, w.Body)
	}
}

func TestJianweiPlaybackSwitchDefaultsAndExplicitPermission(t *testing.T) {
	a := newTestApp(t)
	p := map[string]any{"EnableVideoPlaybackTranscoding": true, "EnableAudioPlaybackTranscoding": true, "EnablePlaybackRemuxing": true, "IsAdministrator": true}
	a.embyApplyPlaybackPolicy(p)
	for _, k := range []string{"EnableVideoPlaybackTranscoding", "EnableAudioPlaybackTranscoding", "EnablePlaybackRemuxing"} {
		if p[k] != false {
			t.Fatal("default enabled", k)
		}
	}
	a.cfg().MediaVideoTranscoding = true
	a.cfg().MediaPlaybackRemux = true
	a.embyApplyPlaybackPolicy(p)
	if p["EnableVideoPlaybackTranscoding"] != true || p["EnablePlaybackRemuxing"] != true || p["EnableAudioPlaybackTranscoding"] != false || p["IsAdministrator"] != true {
		t.Fatal("explicit policy overwrote unrelated permissions")
	}
	for _, method := range []string{"GET", "PUT"} {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest(method, "/api/v2/integrations/media-playback-policy", strings.NewReader(`{"video":true}`)))
		if w.Code < 400 {
			t.Fatal("server policy without authorization")
		}
	}
}
