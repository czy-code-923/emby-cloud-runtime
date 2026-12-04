package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestJianweiAlternateVersionUsesVerifiedOwnerAndOriginalPlaybackSubject(t *testing.T) {
	for _, tc := range []struct {
		name, source, method     string
		denied, missing, changed bool
		want                     int
	}{
		{name: "get alternate", source: "alternate", method: "GET", want: 302},
		{name: "head alternate", source: "alternate", method: "HEAD", want: 200},
		{name: "ordinary source", source: "primary", method: "GET", want: 302},
		{name: "forged source", source: "unrelated", method: "GET", want: 409},
		{name: "route denied", source: "alternate", method: "GET", denied: true, want: 403},
		{name: "native access denied", source: "alternate", method: "GET", missing: true, want: 403},
		{name: "changed target", source: "alternate", method: "GET", changed: true, want: 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			privatePath := "http://jianwei-scheduler:8090/internal/source/alternate/file.mkv?sig=fixture"
			primary := map[string]any{"Id": "primary", "ItemId": "66", "Path": "http://jianwei-scheduler:8090/internal/source/main/file.mkv?sig=fixture"}
			native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Emby-Token") != "fixture-token" {
					t.Error("lost native user subject")
				}
				switch r.URL.Path {
				case "/Users/user/Items/66":
					json.NewEncoder(w).Encode(map[string]any{"Id": "66", "MediaSources": []any{primary, map[string]any{"Id": "alternate", "ItemId": "67", "Path": privatePath}}})
				case "/Users/user/Items/67":
					if tc.missing {
						w.WriteHeader(403)
						return
					}
					path := privatePath
					if tc.changed {
						path += "changed"
					}
					json.NewEncoder(w).Encode(map[string]any{"Id": "67", "MediaSources": []any{map[string]any{"Id": "alternate", "ItemId": "67", "Path": path}}})
				default:
					t.Error("unexpected native request", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer native.Close()
			a.cfg().EmbyURL = native.URL
			calls := 0
			resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body map[string]string
				json.NewDecoder(r.Body).Decode(&body)
				expectedOwner := "67"
				if tc.source == "primary" {
					expectedOwner = ""
				}
				if body["emby_item_id"] != "66" || body["source_item_id"] != expectedOwner || body["media_source_id"] != tc.source {
					t.Error("wrong resource owner or playback subject", body)
				}
				if tc.method == "HEAD" {
					json.NewEncoder(w).Encode(map[string]any{"mode": "metadata", "size": int64(98888781986), "content_type": "video/x-matroska"})
					return
				}
				json.NewEncoder(w).Encode(map[string]string{"mode": "redirect", "url": "https://cdn.example.test/file.mkv"})
			}))
			defer resolver.Close()
			t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
			t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
			uri, _ := url.Parse("/Videos/66/stream.mkv?MediaSourceId=" + tc.source)
			req := httptest.NewRequest(tc.method, uri.String(), nil)
			req.Header.Set("X-Emby-Token", "fixture-token")
			scope := &mediaRouteScope{a: a, uid: "user", token: "fixture-token", roots: map[string]bool{}, memo: map[string]bool{"67": !tc.denied}}
			out := httptest.NewRecorder()
			if !a.tryMediaResolver(out, req, uri, "user", scope) || out.Code != tc.want {
				t.Fatal("alternate request", out.Code, out.Body.String())
			}
			if (tc.want < 400) != (calls == 1) {
				t.Fatal("unauthorized or stale source reached resolver", calls)
			}
			if tc.method == "HEAD" && (out.Header().Get("Content-Length") != "98888781986" || out.Body.Len() != 0) {
				t.Fatal("large alternate HEAD is invalid")
			}
		})
	}
}

func TestJianweiRouteScopeRemovesForeignAlternateVersions(t *testing.T) {
	scope := &mediaRouteScope{roots: map[string]bool{}, memo: map[string]bool{"67": true, "68": false}}
	body := map[string]any{"Id": "66", "UserData": map[string]any{"IsFavorite": true}, "MediaSources": []any{map[string]any{"Id": "main", "ItemId": "66"}, map[string]any{"Id": "allowed", "ItemId": "67"}, map[string]any{"Id": "foreign", "ItemId": "68"}}}
	result, err := scope.filterJSON(context.Background(), body, false)
	if err != nil {
		t.Fatal(err)
	}
	got := result.(map[string]any)
	if len(got["MediaSources"].([]any)) != 2 || !got["UserData"].(map[string]any)["IsFavorite"].(bool) {
		t.Fatal("version scope or per-user state changed")
	}
}

func TestJianweiEnrichmentHidesOnlyKnownUnavailableVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDs []string `json:"ids"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.IDs) != 2 {
			t.Error("alternate owner was not queried", body.IDs)
		}
		json.NewEncoder(w).Encode(map[string]any{"items": map[string]any{
			"66": map[string]any{"size": 100, "extension": "mkv", "sources": map[string]any{"primary": map[string]any{"size": 100, "extension": "mkv", "available": true}}},
			"67": map[string]any{"size": 200, "extension": "mkv", "sources": map[string]any{"alternate": map[string]any{"size": 200, "extension": "mkv", "available": false}}},
		}})
	}))
	defer server.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", server.URL+"/internal/resolve")
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", "fixture-key")
	body := map[string]any{"Id": "66", "Type": "Movie", "Size": 200, "UserData": map[string]any{"IsFavorite": true}, "MediaSources": []any{map[string]any{"Id": "primary", "ItemId": "66", "Size": 100}, map[string]any{"Id": "alternate", "ItemId": "67", "Size": 200}}}
	a := &App{}
	a.enrichCompanionMedia(context.Background(), body)
	if len(body["MediaSources"].([]any)) != 1 || numberValue(body["Size"]) != 100 || body["Id"] != "66" || !body["UserData"].(map[string]any)["IsFavorite"].(bool) {
		t.Fatal("unavailable source leaked or identity changed", body)
	}
}

func TestJianweiUnavailableMappedVersionNeverFallsBackToEmby(t *testing.T) {
	for _, code := range []int{404, 409} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			a := newTestApp(t)
			native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"Id": "66", "MediaSources": []any{map[string]any{"Id": "primary", "ItemId": "66", "Path": "http://jianwei-scheduler:8090/internal/source/main/file.mkv?sig=fixture"}}})
			}))
			defer native.Close()
			a.cfg().EmbyURL = native.URL
			resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
			defer resolver.Close()
			t.Setenv("JW_MEDIA_RESOLVER_URL", resolver.URL)
			t.Setenv("JW_MEDIA_RESOLVER_SECRET", strings.Repeat("x", 40))
			uri, _ := url.Parse("/Videos/66/stream.mkv?MediaSourceId=primary")
			req := httptest.NewRequest("GET", uri.String(), nil)
			req.Header.Set("X-Emby-Token", "fixture-token")
			out := httptest.NewRecorder()
			if !a.tryMediaResolver(out, req, uri, "user") || out.Code != 409 {
				t.Fatal("missing mapping proxied or misclassified", out.Code)
			}
		})
	}
}
