package api

import (
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJianweiMixedLibraryPresentationKeepsNativeMediaIdentity(t *testing.T) {
	rows := map[string]any{"Items": []any{
		map[string]any{"Id": "doc", "Type": "CollectionFolder", "CollectionType": "", "Name": "纪录片", "UserData": map[string]any{"Played": true}},
		map[string]any{"Id": "film", "Type": "Movie", "CollectionType": ""},
		map[string]any{"Id": "folder", "Type": "Folder", "CollectionType": ""},
		map[string]any{"Id": "typed", "Type": "CollectionFolder", "CollectionType": "movies"},
	}}
	projectMixedLibraryViews(rows)
	items := rows["Items"].([]any)
	if items[0].(map[string]any)["CollectionType"] != "tvshows" || items[0].(map[string]any)["Id"] != "doc" {
		t.Fatal("mixed view compatibility missing")
	}
	if items[1].(map[string]any)["Type"] != "Movie" || items[2].(map[string]any)["CollectionType"] != "" || items[3].(map[string]any)["CollectionType"] != "movies" {
		t.Fatal("native media or typed library changed")
	}
}

func TestJianweiMixedLibraryProxyPreservesScopePaginationAndEpisodes(t *testing.T) {
	a := newTestApp(t)
	a.cfg().BotInternalSecret = strings.Repeat("mixed-secret", 4)
	user, err := a.store().CreateUser(store.User{Username: "mixed-viewer", EmbyID: "viewer", Role: store.RoleNormal, Active: true, ExpiredAt: time.Now().Unix() + 86400})
	if err != nil {
		t.Fatal(err)
	}
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "viewer-token" {
			t.Error("native user token replaced")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/Views"):
			fmt.Fprint(w, `{"Items":[{"Id":"mixed","Name":"纪录片","Type":"CollectionFolder","CollectionType":""},{"Id":"secret","Name":"私有库","Type":"CollectionFolder","CollectionType":"movies"}],"TotalRecordCount":2}`)
		case strings.Contains(r.URL.Path, "/Ancestors"):
			if strings.Contains(r.URL.Path, "series") || strings.Contains(r.URL.Path, "/ep/") {
				fmt.Fprint(w, `[{"Id":"mixed"}]`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		case r.URL.Path == "/Items":
			q := r.URL.Query()
			if q.Get("ParentId") == "mixed" {
				if q.Get("IncludeItemTypes") != "Movie,Series" || q.Get("Recursive") != "true" || q.Get("StartIndex") != "1" || q.Get("Limit") != "1" || q.Get("IsFolder") != "" {
					t.Error("mixed grid lost filters or native pagination", q)
				}
				fmt.Fprint(w, `{"Items":[{"Id":"film","ParentId":"mixed","Type":"Movie","UserData":{"PlaybackPositionTicks":123}}],"TotalRecordCount":2,"StartIndex":1}`)
			} else {
				if q.Get("ParentId") != "series" || q.Get("IncludeItemTypes") != "Episode" {
					t.Error("episode query was widened")
				}
				fmt.Fprint(w, `{"Items":[{"Id":"ep","ParentId":"series","Type":"Episode"}],"TotalRecordCount":1}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	if err = a.store().SavePlaybackRoutes([]store.PlaybackRoute{{Host: "mixed.example.test", Restricted: true, LibraryIDs: []string{"mixed"}}}, 0); err != nil {
		t.Fatal(err)
	}
	call := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/v2/internal/emby-proxy", nil)
		for k, v := range map[string]string{"X-JW-Gateway": a.cfg().BotInternalSecret, "X-JW-Host": "mixed.example.test", "X-JW-URI": path, "X-JW-Method": "GET", "X-Emby-Token": "viewer-token"} {
			r.Header.Set(k, v)
		}
		permit := httptest.NewRecorder()
		a.writeMediaPermit(permit, r, user.UID)
		r.Header.Set("X-JW-Permit", permit.Header().Get("X-JW-Permit"))
		w := httptest.NewRecorder()
		a.handleScopedMediaProxy(w, r, nil)
		return w
	}
	w := call("/Users/viewer/Views")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"CollectionType":"tvshows"`) || strings.Contains(w.Body.String(), "私有库") {
		t.Fatal("mixed view or isolation failed", w.Code, w.Body)
	}
	w = call("/Items?ParentId=mixed&IncludeItemTypes=Series&IsFolder=true&StartIndex=1&Limit=1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Type":"Movie"`) || !strings.Contains(w.Body.String(), `"TotalRecordCount":2`) || !strings.Contains(w.Body.String(), `"PlaybackPositionTicks":123`) {
		t.Fatal("mixed result modified native item or pagination", w.Code, w.Body)
	}
	w = call("/Items?ParentId=series&IncludeItemTypes=Episode")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Type":"Episode"`) {
		t.Fatal("episode query failed", w.Code, w.Body)
	}
	w = call("/Items?ParentId=secret&IncludeItemTypes=Series")
	if w.Code != 403 {
		t.Fatal("off-route library escaped", w.Code, w.Body)
	}
}

func TestJianweiMixedLibraryDeletedRootIsNotGlobalFallback(t *testing.T) {
	a := newTestApp(t)
	native := httptest.NewServer(http.NotFoundHandler())
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	r := httptest.NewRequest("GET", "https://example.test", nil)
	r.Header.Set("X-JW-Host", "mixed.example.test")
	a.rememberMixedLibraries(r, "viewer", "old-token", map[string]any{"Items": []any{map[string]any{"Id": "removed", "Type": "CollectionFolder", "CollectionType": ""}}})
	a.rememberMixedLibraries(r, "viewer", "old-token", map[string]any{"Items": []any{}})
	scope := &mediaRouteScope{roots: map[string]bool{"removed": true}}
	uri, _ := http.NewRequest("GET", "/Items?ParentId=removed&IncludeItemTypes=Series", nil)
	w := httptest.NewRecorder()
	if !a.rewriteMixedLibraryQuery(w, r, uri.URL, "viewer", "old-token", scope) || w.Code != 410 {
		t.Fatal("deleted library did not fail closed", w.Code)
	}
}

func TestJianweiMixedLibraryHiddenViewIsNotDeleted(t *testing.T) {
	a := newTestApp(t)
	native := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "hidden-token" {
			t.Fatal("wrong native subject")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Id":"hidden","Type":"CollectionFolder","CollectionType":""}`)
	}))
	defer native.Close()
	a.cfg().EmbyURL = native.URL
	r := httptest.NewRequest("GET", "https://example.test", nil)
	a.rememberMixedLibraries(r, "viewer", "hidden-token", map[string]any{"Items": []any{map[string]any{"Id": "hidden", "Type": "CollectionFolder"}}})
	a.rememberMixedLibraries(r, "viewer", "hidden-token", map[string]any{"Items": []any{}})
	uri, _ := http.NewRequest("GET", "/Items?ParentId=hidden&IncludeItemTypes=Series", nil)
	w := httptest.NewRecorder()
	if a.rewriteMixedLibraryQuery(w, r, uri.URL, "viewer", "hidden-token", &mediaRouteScope{roots: map[string]bool{"hidden": true}}) {
		t.Fatal("hidden but readable library rejected", w.Code, w.Body)
	}
	if uri.URL.Query().Get("IncludeItemTypes") != "Movie,Series" {
		t.Fatal("hidden library compatibility missing")
	}
}
