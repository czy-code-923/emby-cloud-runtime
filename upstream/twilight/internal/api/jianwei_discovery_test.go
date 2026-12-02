package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

func TestJianweiMemberRankIncludesMoviesAndWholeSeries(t *testing.T) {
	a := newTestApp(t)
	a.cfg().PlayRankEnabled = true
	a.cfg().PlayRankUserVisible = true
	u, err := a.store().CreateUser(store.User{Username: "private-viewer", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for _, record := range []store.PlaybackRecord{
		{UID: u.UID, ItemID: "film-a", Title: "Film", MediaType: "Movie", PlayedAt: now - 3, Duration: 60},
		{UID: u.UID, ItemID: "ep1", Title: "Pilot", SeriesName: "Series", MediaType: "Episode", PlayedAt: now - 2, Duration: 30},
		{UID: u.UID, ItemID: "ep2", Title: "Next", SeriesName: "Series", MediaType: "Episode", PlayedAt: now - 1, Duration: 40},
	} {
		if err := a.store().AddPlaybackRecord(record); err != nil {
			t.Fatal(err)
		}
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Items":[{"Id":"ep1","Type":"Episode","SeriesId":"series-1"},{"Id":"ep2","Type":"Episode","SeriesId":"series-1"}]}`))
	}))
	defer remote.Close()
	a.cfg().EmbyURL, a.cfg().EmbyToken = remote.URL, "fixture"
	w := httptest.NewRecorder()
	a.handleMemberRank(w, httptest.NewRequest("GET", "/api/v2/miniapp/rank", nil), nil)
	var result struct {
		Data struct {
			Items []struct {
				Title  string `json:"title"`
				Poster string `json:"poster_url"`
				Plays  int    `json:"plays"`
			} `json:"items"`
		} `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Data.Items) != 2 {
		t.Fatal("missing movie or merged series", w.Body)
	}
	items := result.Data.Items
	if items[0].Title != "Series" || items[0].Plays != 2 || items[0].Poster != "/api/v2/miniapp/media/series-1/image" || items[1].Title != "Film" || items[1].Poster != "/api/v2/miniapp/media/film-a/image" {
		t.Fatalf("wrong mixed ranking or artwork: %+v", items)
	}
	if strings.Contains(w.Body.String(), "private-viewer") || strings.Contains(w.Body.String(), `"uid"`) {
		t.Fatal("member rank exposed identity")
	}
	for _, filter := range []struct {
		query, title string
		count        int
	}{
		{"range=day&group_by=movie&sort_by=duration", "Film", 1},
		{"range=month&group_by=series&sort_by=plays", "Series", 1},
		{"range=all&group_by=combined&sort_by=duration", "Series", 2},
	} {
		w = httptest.NewRecorder()
		a.handleMemberRank(w, httptest.NewRequest("GET", "/api/v2/miniapp/rank?"+filter.query, nil), nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Data.Items) != filter.count || result.Data.Items[0].Title != filter.title {
			t.Fatal("rank filter mismatch", filter.query, w.Body)
		}
	}
}

func TestJianweiDiscoveryUsesBoundEmbyUserAndSafeProjection(t *testing.T) {
	a := newTestApp(t)
	var favoriteWrites atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Users/bound-user/Items":
			if r.URL.Query().Get("Limit") != "20" || r.URL.Query().Get("IsFavorite") != "true" {
				t.Error("unbounded favorites query")
			}
			_, _ = w.Write([]byte(`{"Items":[{"Id":"42","Name":"Fixture film","Type":"Movie","Path":"private-path","UserData":{"IsFavorite":true}}],"TotalRecordCount":1}`))
		case "/Users/bound-user/Items/42":
			_, _ = w.Write([]byte(`{"Id":"42","Name":"Fixture film"}`))
		case "/Users/bound-user/FavoriteItems/42":
			if r.Method != "DELETE" {
				t.Error("unexpected mutation")
			}
			favoriteWrites.Add(1)
			w.WriteHeader(204)
		default:
			t.Error("foreign user or unexpected upstream path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer remote.Close()
	a.cfg().EmbyURL = remote.URL
	a.cfg().EmbyToken = "fixture-admin-token"
	u, err := a.store().CreateUser(store.User{Username: "bound", EmbyID: "bound-user", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	request := func(path, body string, handler HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), principalKey, principal{User: u}))
		w := httptest.NewRecorder()
		handler(w, r, nil)
		return w
	}
	w := request("/api/v2/miniapp/favorites?user_id=other", "", a.handleMemberLibrary)
	if w.Code != 200 || strings.Contains(w.Body.String(), "private-path") || strings.Contains(w.Body.String(), "fixture-admin-token") {
		t.Fatal("unsafe favorites result", w.Body)
	}
	w = request("/api/v2/miniapp/favorite", `{"uid":999,"emby_id":"other","item_id":"42","favorite":false}`, a.handleMemberFavorite)
	if w.Code != 200 || favoriteWrites.Load() != 1 {
		t.Fatal("own favorite update failed", w.Body)
	}
	w = request("/api/v2/miniapp/favorite", `{"item_id":"../Users/other","favorite":true}`, a.handleMemberFavorite)
	if w.Code < 400 || favoriteWrites.Load() != 1 {
		t.Fatal("path traversal accepted")
	}
	a.cfg().PlayRankEnabled = false
	if w = request("/api/v2/miniapp/rank", "", a.handleMemberRank); w.Code != 403 {
		t.Fatal("rank feature gate bypassed")
	}
}

func TestJianweiCallbackWireTransportUsesEditAndNoNewMessage(t *testing.T) {
	a := newTestApp(t)
	a.cfg().TelegramMode = true
	a.cfg().TelegramBotToken = "fixture"
	var edits, sends atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			sends.Add(1)
		}
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			edits.Add(1)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["message_id"] != float64(777) {
			t.Error("lost callback message identifier")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":777}}`))
	}))
	defer remote.Close()
	a.cfg().TelegramAPIURL = remote.URL
	ctx := context.WithValue(context.Background(), memberPanelContextKey{}, memberPanelTarget{ChatID: 4321, MessageID: 777})
	if err := a.telegramSendMessage(ctx, int64(4321), "fixture button result"); err != nil {
		t.Fatal(err)
	}
	if edits.Load() != 1 || sends.Load() != 0 {
		t.Fatal("callback response created a new message")
	}
}
