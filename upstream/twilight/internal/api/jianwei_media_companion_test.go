package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/config"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMediaImageCapabilityIsImageHostAndDeviceBound(t *testing.T) {
	a := &App{}
	a.runtime.Store(&runtimeState{cfg: config.Config{BotInternalSecret: "fixture-internal-secret-at-least-32-characters"}})
	tag := a.imageCapabilityTag("private-native-token", "phone", "ordinary.example", "/items/13/images/primary", "native-tag")
	if strings.Contains(tag, "private-native-token") || !strings.HasPrefix(tag, "jwimg_") {
		t.Fatal("credential not encrypted")
	}
	for _, tc := range []struct {
		path, host, device, method string
		allowed                    bool
	}{
		{"/Items/13/Images/Primary", "ordinary.example", "", "GET", true},
		{"/emby/Items/13/Images/Primary/0", "ordinary.example", "phone", "HEAD", true},
		{"/Items/14/Images/Primary", "ordinary.example", "", "GET", false},
		{"/Items/13/Images/Primary", "exclusive.example", "", "GET", false},
		{"/Items/13/Images/Primary", "ordinary.example", "spoofed", "GET", false},
		{"/Videos/13/stream.mp4", "ordinary.example", "", "GET", false},
		{"/Items/13/Images/Primary", "ordinary.example", "", "POST", false},
	} {
		uri, _ := url.Parse(tc.path + "?tag=" + tag)
		r := httptest.NewRequest(tc.method, uri.String(), nil)
		r.Header.Set("X-JW-Host", tc.host)
		if tc.device != "" {
			r.Header.Set("X-Emby-Device-Id", tc.device)
		}
		native, err := a.restoreImageCapability(r, uri)
		if tc.allowed && (err != nil || native != "native-tag" || r.Header.Get("X-Emby-Token") != "private-native-token") {
			t.Fatal("legitimate image capability failed", tc.path, err)
		}
		if !tc.allowed && err == nil {
			t.Fatal("capability expanded access", tc.path, tc.host)
		}
	}
}

func TestMediaImageCapabilitiesCoverSeasonsAndMusicWithoutSigningUsers(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = "fixture-season-image-secret-at-least-32-characters"
	uri, _ := url.Parse("/Shows/61/Seasons")
	r := httptest.NewRequest(http.MethodGet, uri.String(), nil)
	r.Header.Set("X-Emby-Token", "fixture-native-token")
	r.Header.Set("X-Emby-Device-Id", "phone")
	r.Header.Set("X-JW-Host", "ordinary.example")
	for _, kind := range []string{"Season", "MusicAlbum", "MusicArtist", "Audio", "BoxSet", "CollectionFolder", "UserView", "Folder", "UserRootFolder", "Playlist", "Video", "Photo", "PhotoAlbum", "Book", "Person", "Studio", "Genre", "MusicGenre", "User"} {
		item := map[string]any{"Id": "64", "Type": kind, "ImageTags": map[string]any{"Primary": "native-season-tag"}, "SeriesId": "61", "SeriesPrimaryImageTag": "native-series-tag"}
		a.signMediaImages(r, uri, map[string]any{"Items": []any{item}})
		tag := item["ImageTags"].(map[string]any)["Primary"].(string)
		if kind == "User" {
			if tag != "native-season-tag" {
				t.Fatal("non-media image acquired a media capability")
			}
			continue
		}
		imageURI, _ := url.Parse("/Items/64/Images/Primary?tag=" + url.QueryEscape(tag))
		image := httptest.NewRequest(http.MethodHead, imageURI.String(), nil)
		image.Header.Set("X-JW-Host", "ordinary.example")
		if native, err := a.restoreImageCapability(image, imageURI); err != nil || native != "native-season-tag" || image.Header.Get("X-Emby-Token") != "fixture-native-token" {
			t.Fatal(kind, "season or music image unavailable", err)
		}
		if item["Id"] != "64" || item["Type"] != kind || !strings.HasPrefix(asString(item["SeriesPrimaryImageTag"]), "jwimg_") {
			t.Fatal("native identity or parent cover lost", kind)
		}
	}
}

func TestMediaActorSummaryImagesHaveStandardBoundCapabilities(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = "fixture-actor-secret-at-least-32-characters"
	uri, _ := url.Parse("/Items/61")
	r := httptest.NewRequest(http.MethodGet, uri.String(), nil)
	r.Header.Set("X-Emby-Token", "fixture-native-token")
	r.Header.Set("X-Emby-Device-Id", "phone")
	r.Header.Set("X-JW-Host", "ordinary.example")
	person := map[string]any{"Id": "123", "Type": "Actor", "Name": "演员", "PrimaryImageTag": "native-person"}
	a.signMediaImages(r, uri, map[string]any{"Id": "61", "Type": "Series", "People": []any{person}})
	tag := asString(person["PrimaryImageTag"])
	if tag == "native-person" || person["ImageTags"].(map[string]any)["Primary"] != tag {
		t.Fatal("actor image not normalized")
	}
	imageURI, _ := url.Parse("/Items/123/Images/Primary?tag=" + url.QueryEscape(tag))
	request := httptest.NewRequest(http.MethodHead, imageURI.String(), nil)
	request.Header.Set("X-JW-Host", "ordinary.example")
	if native, err := a.restoreImageCapability(request, imageURI); err != nil || native != "native-person" {
		t.Fatal("actor capability failed", err)
	}
	request.Header.Set("X-JW-Host", "other.example")
	if _, err := a.restoreImageCapability(request, imageURI); err == nil {
		t.Fatal("actor image crossed playback line")
	}
}

func TestMiniMediaManagerAllowsDailyActionsOnly(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		allowed      bool
	}{
		{"GET", "/api/jobs", true}, {"GET", "/api/search/poster/abc.jpg", true},
		{"POST", "/api/jobs/job/attach", true}, {"POST", "/api/feeds/entries/entry/execute", true},
		{"POST", "/api/metadata/rescrape", true}, {"PUT", "/api/subscriptions/subscription", true},
		{"POST", "/api/requests/request/archive", true}, {"POST", "/api/requests/request/restore", true},
		{"POST", "/api/shares", true}, {"GET", "/api/shares/accounts", true},
		{"POST", "/api/shares/share/resolve", true}, {"GET", "/api/cloud/browse", true},
		{"POST", "/api/shares/share/delete", false}, {"PUT", "/api/shares/share", false},
		{"GET", "/api/security", false}, {"PUT", "/api/security/account", false},
		{"GET", "/api/system", false}, {"PUT", "/api/connectors/id", false},
		{"POST", "/api/system/action", false}, {"DELETE", "/api/jobs/id", false},
		{"POST", "/api/gateway/policy", false}, {"GET", "/internal/media-info", false},
	} {
		if miniMediaOperationAllowed(tc.method, tc.path) != tc.allowed {
			t.Fatal(tc)
		}
	}
}

func TestMiniMediaManagerUsesExistingAdminSessionAndSignedBridge(t *testing.T) {
	app := newTestApp(t)
	app.cfg().TelegramMode = true
	app.cfg().TelegramBotToken = "fixture-token"
	user, _, err := app.store().EnsureTelegramProfile(9123, "member", "unusable-fixture", -1)
	if err != nil {
		t.Fatal(err)
	}
	proof := miniTestProof("fixture-token", time.Now().Unix())
	login := doJSON(app, "POST", "/api/v2/miniapp/session", `{"init_data":`+strconvQuote(proof)+`,"request_id":"`+strings.Repeat("a", 64)+`"}`, nil)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing mini session")
	}
	secret := "fixture-admin-bridge-secret-at-least-32-characters"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><head></head><body>fixture</body></html>"))
			return
		}
		if r.Header.Get("Cookie") != "" {
			t.Error("unrelated cookie leaked")
		}
		stamp, nonce, uid := r.Header.Get("X-JW-Admin-Time"), r.Header.Get("X-JW-Admin-Nonce"), r.Header.Get("X-JW-Admin-Id")
		hash := sha256.Sum256(nil)
		message := strings.Join([]string{stamp, nonce, uid, r.Method, r.URL.RequestURI(), hex.EncodeToString(hash[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(message))
		if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-JW-Admin-Signature"))) {
			t.Error("unsigned bridge")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"items":[]}`))
	}))
	defer upstream.Close()
	t.Setenv("JW_MEDIA_ADMIN_URL", upstream.URL)
	t.Setenv("JW_MEDIA_ADMIN_SECRET", secret)
	endpoint := "/api/v2/miniapp/admin/media-manager"
	if response := doJSON(app, "GET", endpoint, "", cookies); response.Code != 403 {
		t.Fatal("normal user acquired management", response.Code)
	}
	_, err = app.store().UpdateUser(user.UID, func(u *store.User) error { u.Role = store.RoleAdmin; return nil })
	if err != nil {
		t.Fatal(err)
	}
	response := doJSON(app, "GET", endpoint, "", cookies)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `data-mini="true"`) || !strings.Contains(response.Body.String(), `<base href="`+endpoint+`/">`) {
		t.Fatal("mini HTML rewrite failed", response.Code, response.Body.String())
	}
	if response.Header().Get("X-Frame-Options") != "" || !strings.Contains(response.Header().Get("Content-Security-Policy"), "https://web.telegram.org") {
		t.Fatal("mini frame blocked")
	}
	if response := doJSON(app, "GET", endpoint+"/api/jobs?archived=false", "", cookies); response.Code != 200 {
		t.Fatal("signed daily operation failed", response.Code, response.Body.String())
	}
	if response := doJSON(app, "GET", endpoint+"/api/security", "", cookies); response.Code != 403 {
		t.Fatal("mini exposed security settings", response.Code)
	}
	if response := doJSON(app, "GET", endpoint+"/api/jobs", "", nil); response.Code != 401 {
		t.Fatal("anonymous management", response.Code)
	}
}

func strconvQuote(s string) string { raw, _ := json.Marshal(s); return string(raw) }

func TestCompanionEnrichmentPreservesNativeIdentityAndUserData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/media-info" || r.Header.Get("X-JW-Resolver") != "fixture-key" {
			t.Error("unexpected bridge request")
		}
		json.NewEncoder(w).Encode(map[string]any{"items": map[string]any{"13": map[string]any{"size": 64657027, "extension": "mp4"}}})
	}))
	defer server.Close()
	t.Setenv("JW_MEDIA_RESOLVER_URL", server.URL+"/internal/resolve")
	t.Setenv("JW_MEDIA_RESOLVER_SECRET", "fixture-key")
	data := map[string]any{"Items": []any{map[string]any{"Id": "13", "Type": "Movie", "Size": float64(0), "UserData": map[string]any{"IsFavorite": true}, "MediaSources": []any{map[string]any{"Id": "native-source", "Size": float64(0), "Container": "strm"}}}, map[string]any{"Id": "14", "Type": "Movie", "Size": float64(100)}}}
	a := &App{}
	a.enrichCompanionMedia(context.Background(), data)
	items := data["Items"].([]any)
	movie := items[0].(map[string]any)
	if numberValue(movie["Size"]) != 64657027 || movie["Id"] != "13" || movie["UserData"].(map[string]any)["IsFavorite"] != true {
		t.Fatal("native metadata lost")
	}
	source := movie["MediaSources"].([]any)[0].(map[string]any)
	if numberValue(source["Size"]) != 64657027 || source["Id"] != "native-source" || source["Container"] != "mp4" {
		t.Fatal("media source was not enriched safely")
	}
	if numberValue(items[1].(map[string]any)["Size"]) != 100 {
		t.Fatal("unrelated item changed")
	}
}
