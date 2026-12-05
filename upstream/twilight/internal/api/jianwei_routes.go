package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/prejudice-studio/twilight/internal/store"
)

type playbackRouteEntry struct {
	Host    string `json:"host"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`
	Profile string `json:"profile"`
	Enabled bool   `json:"enabled"`
}

func (a *App) playbackRouteEntries() []playbackRouteEntry {
	entries := []playbackRouteEntry{}
	seen := map[string]bool{}
	cfg := a.cfg()
	primary := ""
	add := func(name, raw, kind string, enabled bool) {
		u, e := url.Parse(raw)
		if e != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
			return
		}
		host := normalizedPlaybackHost(u)
		if seen[host] {
			return
		}
		seen[host] = true
		profile := ""
		if u.Scheme == "https" && (u.Port() == "" || u.Port() == "443") {
			sum := sha256.Sum256([]byte(strings.ToLower(u.Hostname())))
			profile = fmt.Sprintf("playback-%x", sum[:6])
			if primary == "" && kind == "ordinary" {
				profile = "playback"
				primary = host
			}
		}
		entries = append(entries, playbackRouteEntry{host, name, raw, kind, profile, enabled})
	}
	add("普通播放入口", cfg.EmbyPublicURL, "ordinary", true)
	for _, line := range cfg.EmbyURLList {
		add(line.Name, line.URL, "ordinary", true)
	}
	add("白名单播放入口", cfg.EmbyWhitelistURL, "whitelist", true)
	for _, line := range cfg.EmbyWhitelistURLList {
		add(line.Name, line.URL, "whitelist", true)
	}
	for _, s := range a.store().Services().Items {
		for i, line := range s.Lines {
			add(fmt.Sprintf("%s · %d", s.Name, i+1), line, s.ID, s.Enabled)
		}
	}
	return entries
}
func (a *App) handleAdminPlaybackRoutes(w http.ResponseWriter, r *http.Request, _ Params) {
	if requireAdmin(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var folders []map[string]any
	upstreamErr := a.embyGet(ctx, "/Library/VirtualFolders", &folders)
	libraries := []map[string]string{}
	valid := map[string]bool{}
	for _, f := range folders {
		if id := asString(f["ItemId"]); id != "" {
			valid[id] = true
			kind := asString(f["CollectionType"])
			if kind == "" {
				kind = "mixed"
			}
			libraries = append(libraries, map[string]string{"id": id, "name": asString(f["Name"]), "type": kind})
		}
	}
	if r.Method == http.MethodPut {
		if !requireWebUIIntent(w, r, "playback-routes") {
			return
		}
		var b struct {
			Revision int64                 `json:"revision"`
			Items    []store.PlaybackRoute `json:"items"`
		}
		if decodeJSON(r, &b) != nil {
			fail(w, 400, "线路配置无效")
			return
		}
		known := map[string]bool{}
		for _, e := range a.playbackRouteEntries() {
			known[e.Host] = true
		}
		for _, item := range b.Items {
			if !known[item.Host] {
				fail(w, 400, "线路已变化，请刷新后重新选择")
				return
			}
			if item.Restricted && upstreamErr != nil {
				fail(w, 503, "Emby媒体库暂不可读取，原配置未变更")
				return
			}
			for _, id := range item.LibraryIDs {
				if !valid[id] {
					fail(w, 400, "媒体库已变化，请刷新后选择真实媒体库")
					return
				}
			}
		}
		if statusFromError(w, a.store().SavePlaybackRoutes(b.Items, b.Revision)) {
			return
		}
		a.audit(r, "playback_routes_saved", "emby", 0, nil)
		ok(w, "线路媒体库范围已保存，后续请求按线路和账号权限共同核验", nil)
		return
	}
	state := a.store().PlaybackRoutes()
	// Keep stale references visible and removable in the selector. Never turn
	// a deleted selected root into an unrestricted route or silently drop it.
	if upstreamErr == nil {
		seenMissing := map[string]bool{}
		for _, route := range state.Items {
			for _, id := range route.LibraryIDs {
				if !valid[id] && !seenMissing[id] {
					seenMissing[id] = true
					libraries = append(libraries, map[string]string{"id": id, "name": "未找到/已移除媒体库 · " + id, "type": "removed"})
				}
			}
		}
	}
	ok(w, "OK", map[string]any{"revision": state.Revision, "items": state.Items, "entries": a.playbackRouteEntries(), "libraries": libraries, "libraries_available": upstreamErr == nil})
}

func (a *App) playbackRouteScope(host string) ([]string, bool) {
	var selected []string
	restricted := false
	for _, r := range a.store().PlaybackRoutes().Items {
		if r.Host == host && r.Restricted {
			selected, restricted = r.LibraryIDs, true
			break
		}
	}
	for _, s := range a.store().Services().Items {
		for _, raw := range s.Lines {
			u, e := url.Parse(raw)
			if e == nil && normalizedPlaybackHost(u) == host {
				if restricted {
					allowed := map[string]bool{}
					for _, id := range s.LibraryIDs {
						allowed[id] = true
					}
					intersection := []string{}
					for _, id := range selected {
						if allowed[id] {
							intersection = append(intersection, id)
						}
					}
					return intersection, true
				}
				return s.LibraryIDs, true
			}
		}
	}
	return selected, restricted
}
