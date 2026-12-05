package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Mixed libraries retain native Movie/Series identities. The presentation
// profile makes clients that omit an empty CollectionType show the root.
type mixedLibraryEntry struct {
	roots map[string]bool
	gone  map[string]bool
	until time.Time
}

var mixedLibraryCache = struct {
	sync.Mutex
	items map[[32]byte]mixedLibraryEntry
}{items: map[[32]byte]mixedLibraryEntry{}}

func (a *App) mixedLibraryKey(r *http.Request, uid, token string) [32]byte {
	return sha256.Sum256([]byte(a.cfg().EmbyURL + "\x00" + uid + "\x00" + token + "\x00" + r.Header.Get("X-JW-Host")))
}
func mixedLibraryRows(data any) []any {
	switch x := data.(type) {
	case []any:
		return x
	case map[string]any:
		if rows, ok := x["Items"].([]any); ok {
			return rows
		}
		return []any{x}
	}
	return nil
}
func mixedLibraryRoot(row map[string]any) bool {
	kind := asString(row["Type"])
	return (kind == "CollectionFolder" || kind == "UserView") && strings.TrimSpace(asString(row["CollectionType"])) == ""
}
func (a *App) rememberMixedLibraries(r *http.Request, uid, token string, data any) mixedLibraryEntry {
	roots := map[string]bool{}
	for _, value := range mixedLibraryRows(data) {
		if row, ok := value.(map[string]any); ok {
			if id := asString(row["Id"]); id != "" {
				roots[id] = mixedLibraryRoot(row)
			}
		}
	}
	key := a.mixedLibraryKey(r, uid, token)
	mixedLibraryCache.Lock()
	defer mixedLibraryCache.Unlock()
	old := mixedLibraryCache.items[key]
	gone := map[string]bool{}
	for id := range old.gone {
		if _, exists := roots[id]; !exists {
			gone[id] = true
		}
	}
	for id := range old.roots {
		if _, exists := roots[id]; !exists {
			gone[id] = true
		}
	}
	if len(mixedLibraryCache.items) >= 128 {
		for k, v := range mixedLibraryCache.items {
			if time.Now().After(v.until) {
				delete(mixedLibraryCache.items, k)
			}
		}
		if len(mixedLibraryCache.items) >= 128 {
			for k := range mixedLibraryCache.items {
				delete(mixedLibraryCache.items, k)
				break
			}
		}
	}
	if len(gone) > 512 {
		gone = map[string]bool{}
	}
	entry := mixedLibraryEntry{roots, gone, time.Now().Add(30 * time.Second)}
	mixedLibraryCache.items[key] = entry
	return entry
}
func projectMixedLibraryViews(data any) {
	for _, value := range mixedLibraryRows(data) {
		if row, ok := value.(map[string]any); ok && mixedLibraryRoot(row) {
			row["CollectionType"] = "tvshows"
			row["JianweiCollectionType"] = "mixed"
		}
	}
}
func (a *App) mixedLibrariesFor(r *http.Request, uid, token string) (mixedLibraryEntry, error) {
	key := a.mixedLibraryKey(r, uid, token)
	mixedLibraryCache.Lock()
	entry, ok := mixedLibraryCache.items[key]
	mixedLibraryCache.Unlock()
	if ok && time.Now().Before(entry.until) {
		return entry, nil
	}
	endpoint, err := a.validatedEmbyEndpoint("/Users/" + url.PathEscape(uid) + "/Views")
	if err != nil {
		return entry, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return entry, err
	}
	request.Header.Set("X-Emby-Token", token)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return entry, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return entry, fmt.Errorf("native user views unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return entry, fmt.Errorf("native views size exceeded")
	}
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return entry, fmt.Errorf("native views invalid")
	}
	page, valid := data.(map[string]any)
	if !valid {
		return entry, fmt.Errorf("native views shape invalid")
	}
	rows, valid := page["Items"].([]any)
	if !valid || len(rows) > 512 {
		return entry, fmt.Errorf("native views count exceeded")
	}
	return a.rememberMixedLibraries(r, uid, token, data), nil
}
func (a *App) rewriteMixedLibraryQuery(w http.ResponseWriter, r *http.Request, uri *url.URL, uid, token string, scope *mediaRouteScope) bool {
	if r.Method != http.MethodGet || !mediaCollectionPath(strings.ToLower(strings.TrimPrefix(uri.Path, "/emby"))) {
		return false
	}
	q := uri.Query()
	parent := mediaQuery(q, "ParentId")
	if parent == "" || parent == "0" {
		return false
	}
	if !mediaID(parent) {
		fail(w, 400, "媒体库编号无效")
		return true
	}
	types := strings.TrimSpace(mediaQuery(q, "IncludeItemTypes"))
	// Explicit episode/season queries are never widened. Only a root's default
	// Series grid gets mixed Movie+Series items, before native pagination.
	key := a.mixedLibraryKey(r, uid, token)
	mixedLibraryCache.Lock()
	cached := mixedLibraryCache.items[key]
	mixedLibraryCache.Unlock()
	if !strings.EqualFold(types, "Series") && !cached.gone[parent] {
		return false
	}
	roots, err := a.mixedLibrariesFor(r, uid, token)
	if err != nil {
		return false
	} // Keep the original native query and authorization.
	_, exists := roots.roots[parent]
	if !exists || roots.gone[parent] {
		item, status, err := a.mixedLibraryParent(r, uid, token, parent)
		if err != nil {
			if roots.gone[parent] {
				fail(w, 503, "媒体库暂不可核实，请稍后重试")
				return true
			}
			return false
		}
		if status == 404 {
			fail(w, 410, "媒体库已移除，请刷新媒体库列表；资源文件未被删除")
			return true
		}
		if status == 401 || status == 403 {
			fail(w, 403, "媒体库当前不可访问")
			return true
		}
		if status != 200 {
			fail(w, 503, "媒体库暂不可核实，请稍后重试")
			return true
		}
		nextRoots := map[string]bool{}
		for id, value := range roots.roots {
			nextRoots[id] = value
		}
		nextGone := map[string]bool{}
		for id, value := range roots.gone {
			nextGone[id] = value
		}
		roots.roots = nextRoots
		roots.gone = nextGone
		roots.roots[parent] = mixedLibraryRoot(item)
		delete(roots.gone, parent)
		mixedLibraryCache.Lock()
		mixedLibraryCache.items[key] = roots
		mixedLibraryCache.Unlock()
	}
	if roots.roots[parent] && strings.EqualFold(types, "Series") {
		setMediaQuery(q, "IncludeItemTypes", "Movie,Series")
		setMediaQuery(q, "Recursive", "true")
		if strings.EqualFold(mediaQuery(q, "IsFolder"), "true") {
			for k := range q {
				if strings.EqualFold(k, "IsFolder") {
					q.Del(k)
				}
			}
		}
		uri.RawQuery = q.Encode()
	}
	return false
}

func (a *App) mixedLibraryParent(r *http.Request, uid, token, parent string) (map[string]any, int, error) {
	endpoint, err := a.validatedEmbyEndpoint("/Users/" + url.PathEscape(uid) + "/Items/" + url.PathEscape(parent))
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("X-Emby-Token", token)
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, response.StatusCode, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return nil, 0, fmt.Errorf("native parent response exceeded")
	}
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil || asString(data["Id"]) != parent {
		return nil, 0, fmt.Errorf("native parent response invalid")
	}
	return data, 200, nil
}
