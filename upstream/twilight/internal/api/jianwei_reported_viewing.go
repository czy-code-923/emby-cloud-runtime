package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"github.com/prejudice-studio/twilight/internal/store"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var reportedItemKinds = struct {
	sync.Mutex
	items map[[32]byte]struct {
		kind   string
		title  string
		series string
		until  int64
	}
}{items: map[[32]byte]struct {
	kind   string
	title  string
	series string
	until  int64
}{}}

// Progress reports keep working for every authenticated playback host, including
// 302 transfers. The host is deliberately absent from the observation identity.
func (a *App) authenticatedPlaybackReport(r *http.Request, uri *url.URL, uid int64) *store.PlaybackReport {
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	if uid <= 0 || r.Method != "POST" || (path != "/sessions/playing" && path != "/sessions/playing/progress" && path != "/sessions/playing/stopped") || r.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || len(raw) > 65536 {
		return nil
	}
	var b struct {
		ItemID  string `json:"ItemId"`
		Session string `json:"PlaySessionId"`
		Device  string `json:"DeviceId"`
		Ticks   *int64 `json:"PositionTicks"`
		Paused  bool   `json:"IsPaused"`
	}
	if json.Unmarshal(raw, &b) != nil || !mediaID(b.ItemID) || b.Ticks != nil && *b.Ticks < 0 {
		return nil
	}
	_, device, _ := mediaAuthFields(r, uri)
	if token, _, _ := mediaAuthFields(r, uri); device == "" {
		if login, ok := a.store().MediaClientLogin(a.mediaTokenHash(token)); ok {
			device = login.DeviceID
		}
	}
	if device == "" {
		device = b.Device
	}
	if device == "" || len(device) > 512 || len(b.Session) > 512 {
		return nil
	}
	key := sha256.Sum256([]byte(a.cfg().EmbyURL + "\x00" + b.ItemID))
	now := time.Now().Unix()
	reportedItemKinds.Lock()
	cached := reportedItemKinds.items[key]
	reportedItemKinds.Unlock()
	kind := cached.kind
	title, series := cached.title, cached.series
	if cached.until < now {
		metadata := a.embyItemMetadata(r.Context(), []string{b.ItemID})
		kind = strings.ToLower(metadata[b.ItemID].Type)
		title, series = metadata[b.ItemID].Name, metadata[b.ItemID].SeriesName
		if kind != "movie" && kind != "episode" {
			return nil
		}
		reportedItemKinds.Lock()
		if len(reportedItemKinds.items) >= 4096 {
			clear(reportedItemKinds.items)
		}
		reportedItemKinds.items[key] = struct {
			kind   string
			title  string
			series string
			until  int64
		}{kind, title, series, now + 600}
		reportedItemKinds.Unlock()
	}
	position := int64(0)
	if b.Ticks != nil {
		position = *b.Ticks / 10000000
	}
	return &store.PlaybackReport{UID: uid, Device: device, Item: b.ItemID, Session: b.Session, Kind: kind, Title: title, SeriesName: series, Position: position, Paused: b.Paused, Started: path == "/sessions/playing", Stopped: path == "/sessions/playing/stopped"}
}
