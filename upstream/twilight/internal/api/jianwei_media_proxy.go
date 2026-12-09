package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/prejudice-studio/twilight/internal/store"
	"go.uber.org/zap"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type mediaPermit struct {
	UID                      int64 `json:"uid"`
	Until                    int64 `json:"until"`
	Host, URI, Method, Token string
}

func (a *App) writeMediaPermit(w http.ResponseWriter, r *http.Request, uid int64) {
	uri, _ := url.ParseRequestURI(r.Header.Get("X-JW-URI"))
	token, _, _ := mediaAuthFields(r, uri)
	p := mediaPermit{uid, time.Now().Unix() + 30, r.Header.Get("X-JW-Host"), r.Header.Get("X-JW-URI"), r.Header.Get("X-JW-Method"), a.mediaTokenHash(token)}
	raw, _ := json.Marshal(p)
	mac := hmac.New(sha256.New, []byte(a.cfg().BotInternalSecret))
	mac.Write(raw)
	w.Header().Set("X-JW-Permit", base64.RawURLEncoding.EncodeToString(raw)+"."+base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
}
func (a *App) readMediaPermit(r *http.Request, uri *url.URL) (mediaPermit, bool) {
	var p mediaPermit
	secret := a.cfg().BotInternalSecret
	if len(secret) < 16 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-JW-Gateway")), []byte(secret)) != 1 {
		return p, false
	}
	parts := strings.Split(r.Header.Get("X-JW-Permit"), ".")
	if len(parts) != 2 {
		return p, false
	}
	raw, e := base64.RawURLEncoding.DecodeString(parts[0])
	if e != nil || len(raw) > 8192 {
		return p, false
	}
	sig, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil {
		return p, false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) || json.Unmarshal(raw, &p) != nil {
		return p, false
	}
	token, _, _ := mediaAuthFields(r, uri)
	now := time.Now().Unix()
	return p, p.Until >= now && p.Until <= now+30 && p.URI == uri.RequestURI() && p.Host == r.Header.Get("X-JW-Host") && p.Method == r.Method && p.Token == a.mediaTokenHash(token)
}

type routeLookup struct {
	allow bool
	until time.Time
}

var routeLookups = struct {
	sync.Mutex
	items map[[32]byte]routeLookup
}{items: map[[32]byte]routeLookup{}}

type mediaRouteScope struct {
	a          *App
	uid, token string
	roots      map[string]bool
	memo       map[string]bool
	stamp      string
}

func (a *App) handleScopedMediaProxy(w http.ResponseWriter, r *http.Request, _ Params) {
	uri, e := url.ParseRequestURI(r.Header.Get("X-JW-URI"))
	if e != nil || uri.IsAbs() || strings.Contains(uri.Path, "\\") {
		fail(w, 400, "无效媒体请求")
		return
	}
	if err := a.restoreStreamReference(r, uri); err != nil {
		fail(w, 403, "播放引用无效")
		return
	}
	nativeImageTag, imageErr := a.restoreImageCapability(r, uri)
	if imageErr != nil {
		fail(w, 403, "图片访问引用无效")
		return
	}
	p, valid := a.readMediaPermit(r, uri)
	if !valid {
		fail(w, 403, "播放入口验证失败")
		return
	}
	if nativeImageTag != "" {
		q := uri.Query()
		setMediaQuery(q, "tag", nativeImageTag)
		uri.RawQuery = q.Encode()
	}
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	if strings.TrimSuffix(path, "/") == "/users/public" && r.Method == http.MethodGet {
		// Discovery clients may request public users before showing manual
		// login. An empty list is protocol-compatible without exposing accounts.
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		fmt.Fprint(w, `[]`)
		return
	}
	for _, part := range strings.Split(path, "/") {
		if part == "." || part == ".." {
			fail(w, 400, "无效媒体路径")
			return
		}
	}
	for _, prefix := range []string{"/web", "/system/configuration", "/plugins", "/scheduledtasks", "/swagger"} {
		if strings.HasPrefix(path, prefix) {
			fail(w, 403, "请使用安全管理入口")
			return
		}
	}
	if path == "/users" || path == "/users/public" {
		fail(w, 403, "请使用安全管理入口")
		return
	}
	var scope *mediaRouteScope
	proxyUser, proxyFound := a.store().User(p.UID)
	if p.UID > 0 && (!proxyFound || !proxyUser.Active || proxyUser.EmbyID == "" || proxyUser.EmbyDisabled && !proxyUser.EmbyAutoDisabled || !a.embyShouldEnableUser(proxyUser)) {
		fail(w, 403, "媒体账号不可用或权益已到期")
		return
	}
	if p.UID > 0 {
		// All playback hosts share one Emby subject and the original item IDs.
		// Native generic item APIs omit per-user data without an explicit UserId.
		q := uri.Query()
		setMediaQuery(q, "UserId", proxyUser.EmbyID)
		q.Del("jw_stream")
		if r.Method == http.MethodGet {
			setMediaQuery(q, "EnableUserData", "true")
		}
		uri.RawQuery = q.Encode()
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method == http.MethodGet && strings.HasSuffix(path, "/similar") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"Items":[],"TotalRecordCount":0}`)
			return
		}
	}
	if ids, restricted := a.playbackRouteScope(normalizedPlaybackHost(&url.URL{Scheme: "https", Host: p.Host})); restricted && p.UID > 0 && !store.FullMediaAccess(proxyUser, time.Now().Unix()) {
		u, found := a.store().User(p.UID)
		if !found || !u.Active || u.EmbyID == "" {
			fail(w, 403, "媒体账号不可用")
			return
		}
		token, _, _ := mediaAuthFields(r, uri)
		roots := map[string]bool{}
		for _, id := range ids {
			roots[id] = true
		}
		sorted := append([]string{}, ids...)
		sort.Strings(sorted)
		scope = &mediaRouteScope{a, u.EmbyID, token, roots, map[string]bool{}, fmt.Sprint(a.store().PlaybackRoutes().Revision) + ":" + strings.Join(sorted, ",") + ":" + a.servicePolicyStamp(u)}
		if !scope.allowRequest(r, uri) {
			fail(w, 403, "此线路不可访问该媒体库或资源")
			return
		}
		// One-library requests can be scoped by Emby's native ParentId filter,
		// preserving its native ordering, search and pagination.
		q := uri.Query()
		if mediaCollectionPath(path) {
			q.Set("Fields", strings.Trim(q.Get("Fields")+",ParentId,SortName,DateCreated,PremiereDate,UserData", ","))
		}
		uri.RawQuery = q.Encode()
		if r.Method == http.MethodGet && mediaCollectionPath(path) && (mediaQuery(q, "ParentId") == "" || mediaQuery(q, "ParentId") == "0") && mediaQuery(q, "Ids") == "" {
			scope.serveCollection(w, r, uri)
			return
		}
	}
	if p.UID > 0 {
		token, _, _ := mediaAuthFields(r, uri)
		if a.rewriteMixedLibraryQuery(w, r, uri, proxyUser.EmbyID, token, scope) {
			return
		}
	}
	report := a.authenticatedPlaybackReport(r, uri, p.UID)
	if p.UID > 0 && ((r.Method == http.MethodGet || r.Method == http.MethodHead) && mediaDirectItem(uri) != "" || report != nil && !report.Stopped) {
		item := mediaDirectItem(uri)
		token, device, _ := mediaAuthFields(r, uri)
		if login, ok := a.store().MediaClientLogin(a.mediaTokenHash(token)); ok && device == "" {
			device = login.DeviceID
		}
		if report != nil {
			item = report.Item
			device = report.Device
		}
		_, limit := mediaLimits(a.cfg(), proxyUser)
		if device != "" && a.store().ClaimMediaPlayback(p.UID, device, item, time.Now().Unix(), func(u store.User) int { _, n := mediaLimits(a.cfg(), u); return n }) != nil {
			w.Header().Set("Retry-After", "10")
			fail(w, 429, fmt.Sprintf("已达到账号同时播放设备上限（%d），所有线路共用名额", limit))
			return
		}
	}
	if p.UID > 0 && a.tryMediaResolver(w, r, uri, proxyUser.EmbyID, scope) {
		return
	}
	endpoint, e := a.validatedEmbyEndpoint("")
	if e != nil {
		fail(w, 503, "媒体服务不可用")
		return
	}
	upstream, _ := url.Parse(endpoint)
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	director := proxy.Director
	proxy.Director = func(out *http.Request) {
		director(out)
		out.URL.Path = strings.TrimRight(upstream.Path, "/") + uri.Path
		out.URL.RawPath = ""
		out.URL.RawQuery = uri.RawQuery
		out.Host = upstream.Host
		out.Header.Del("Accept-Encoding")
		out.Header.Del("Origin")
		if p.UID > 0 {
			token, device, _ := mediaAuthFields(r, uri)
			if login, ok := a.store().MediaClientLogin(a.mediaTokenHash(token)); ok {
				if device == "" {
					device = login.DeviceID
				}
				out.Header.Set("X-Emby-Device-Id", device)
			}
		}
		for key := range out.Header {
			if strings.HasPrefix(strings.ToLower(key), "x-jw-") {
				out.Header.Del(key)
			}
		}
	}
	proxy.FlushInterval = -1
	playbackEvent := a.companionPlaybackEvent(r, uri, proxyUser.EmbyID)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { fail(w, 502, "媒体服务暂不可用") }
	if p.UID > 0 {
		proxy.ModifyResponse = func(resp *http.Response) error {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				sendCompanionPlayback(playbackEvent)
				if report != nil {
					_ = a.store().ObserveMediaPlayback(*report, time.Now().Unix())
					a.invalidateEmbySessionsSnapshot()
					a.embyDeviceAuditMu.Lock()
					a.embyDeviceAuditUntil = time.Time{}
					a.embyDeviceAuditMu.Unlock()
					if err := a.store().ObservePlaybackReport(*report, time.Now().Unix()); err != nil {
						zap.L().Warn("playback observation persistence failed", zap.Int64("uid", p.UID))
					}
					a.invalidatePlayRankCache()
				}
			}
			resp.Header.Set("Cache-Control", "private, no-store")
			resp.Header.Del("ETag")
			if r.Method == http.MethodHead || resp.StatusCode == http.StatusNoContent || resp.StatusCode < 200 || resp.StatusCode >= 300 || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
				return nil
			}
			raw, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
			resp.Body.Close()
			if e != nil || len(raw) > 8<<20 {
				return fmt.Errorf("bounded media metadata response exceeded")
			}
			var data any
			if json.Unmarshal(raw, &data) != nil {
				return fmt.Errorf("invalid media metadata")
			}
			mediaArray := mediaCollectionPath(path) || path == "/library/mediafolders" || strings.HasSuffix(path, "/views") || strings.Contains(path, "/ancestors") || strings.Contains(path, "/similar") || strings.Contains(path, "/search") || path == "/artists" || path == "/albums" || path == "/genres"
			if scope != nil {
				data, e = scope.filterJSON(r.Context(), data, mediaArray)
			}
			if e != nil {
				return e
			}
			requested := ""
			itemParts := strings.Split(strings.Trim(strings.TrimPrefix(strings.ToLower(uri.Path), "/emby"), "/"), "/")
			if len(itemParts) == 3 && itemParts[0] == "items" && itemParts[2] == "playbackinfo" && mediaID(itemParts[1]) {
				requested = itemParts[1]
			}
			a.enrichCompanionMedia(r.Context(), data, requested)
			if strings.HasSuffix(path, "/views") {
				token, _, _ := mediaAuthFields(r, uri)
				a.rememberMixedLibraries(r, proxyUser.EmbyID, token, data)
			}
			projectMixedLibraryViews(data)
			if strings.HasSuffix(path, "/views") || path == "/library/mediafolders" {
				orderMediaLibraries(data)
			}
			a.projectCompanionStreamPaths(r, uri, data, requested)
			a.signMediaImages(r, uri, data)
			raw, e = json.Marshal(data)
			if e != nil {
				return e
			}
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			resp.ContentLength = int64(len(raw))
			resp.Header.Set("Content-Length", strconv.Itoa(len(raw)))
			resp.Header.Del("Content-Encoding")
			resp.Header.Del("ETag")
			resp.Header.Set("Cache-Control", "private, no-store")
			return nil
		}
	}
	proxy.ServeHTTP(w, r)
}

func mediaCollectionPath(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	return path == "/items" || path == "/items/resume" || len(parts) == 3 && parts[0] == "users" && parts[2] == "items" || len(parts) == 4 && parts[0] == "users" && parts[2] == "items" && (parts[3] == "latest" || parts[3] == "resume")
}
func mediaID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func (s *mediaRouteScope) allowRequest(r *http.Request, uri *url.URL) bool {
	parts := strings.Split(strings.Trim(uri.Path, "/"), "/")
	if len(parts) > 0 && strings.EqualFold(parts[0], "emby") {
		parts = parts[1:]
	}
	labels := make([]string, len(parts))
	for i, v := range parts {
		labels[i] = strings.ToLower(v)
	}
	ids := []string{}
	if len(parts) >= 2 {
		switch labels[0] {
		case "items", "videos", "audio", "shows", "albums", "artists":
			if mediaID(parts[1]) && labels[1] != "counts" && labels[1] != "latest" && labels[1] != "resume" && labels[1] != "nextup" {
				ids = append(ids, parts[1])
			}
		}
	}
	if len(parts) >= 4 && labels[0] == "users" && (labels[2] == "items" || labels[2] == "playeditems" || labels[2] == "favoriteitems") && labels[3] != "latest" && labels[3] != "root" && labels[3] != "resume" {
		ids = append(ids, parts[3])
	}
	for key, values := range uri.Query() {
		switch strings.ToLower(key) {
		case "parentid", "itemid", "ids", "id", "albumids", "artistids", "adjacentto", "startitemid":
			for _, v := range values {
				for _, id := range strings.Split(v, ",") {
					if id != "" && id != "0" {
						ids = append(ids, id)
					}
				}
			}
		}
	}
	if r.Method != "GET" && r.Method != "HEAD" && strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "json") && r.Body != nil {
		raw, e := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if e != nil || len(raw) > 1<<20 {
			return false
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			return false
		}
		if id := asString(body["ItemId"]); id != "" {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if !s.allowed(r.Context(), id, "") {
			return false
		}
	}
	return true
}
func (s *mediaRouteScope) allowed(ctx context.Context, id, parent string) bool {
	if s.roots[id] {
		return true
	}
	if allow, known := s.memo[id]; known {
		return allow
	}
	if parent != "" && s.roots[parent] {
		s.memo[id] = true
		return true
	}
	if !mediaID(id) {
		return false
	}
	key := sha256.Sum256([]byte(s.a.cfg().EmbyURL + "\x00" + s.token + "\x00" + s.stamp + "\x00" + id))
	routeLookups.Lock()
	cached := routeLookups.items[key]
	routeLookups.Unlock()
	if time.Now().Before(cached.until) {
		s.memo[id] = cached.allow
		return cached.allow
	}
	endpoint, e := s.a.validatedEmbyEndpoint("/Items/" + url.PathEscape(id) + "/Ancestors?UserId=" + url.QueryEscape(s.uid))
	if e != nil {
		return false
	}
	var ancestors []map[string]any
	allow := false
	if getJSON(ctx, endpoint, map[string]string{"X-Emby-Token": s.token}, &ancestors) == nil {
		for _, v := range ancestors {
			if s.roots[asString(v["Id"])] {
				allow = true
				break
			}
		}
	}
	if !allow {
		endpoint, _ = s.a.validatedEmbyEndpoint("/Users/" + url.PathEscape(s.uid) + "/Items/" + url.PathEscape(id))
		var item map[string]any
		if getJSON(ctx, endpoint, map[string]string{"X-Emby-Token": s.token}, &item) == nil {
			switch asString(item["Type"]) {
			case "Person", "Studio", "Genre", "MusicGenre", "MusicArtist", "UserRootFolder":
				allow = true
			}
		}
	}
	s.memo[id] = allow
	routeLookups.Lock()
	if len(routeLookups.items) > 4096 {
		routeLookups.items = map[[32]byte]routeLookup{}
	}
	routeLookups.items[key] = routeLookup{allow, time.Now().Add(5 * time.Second)}
	routeLookups.Unlock()
	return allow
}
func (s *mediaRouteScope) filterJSON(ctx context.Context, data any, items bool) (any, error) {
	switch v := data.(type) {
	case []any:
		out := []any{}
		for _, value := range v {
			if item, ok := value.(map[string]any); ok && items && asString(item["Id"]) != "" {
				if !s.allowed(ctx, asString(item["Id"]), asString(item["ParentId"])) {
					continue
				}
			}
			filtered, e := s.filterJSON(ctx, value, false)
			if e != nil {
				return nil, e
			}
			out = append(out, filtered)
		}
		return out, nil
	case map[string]any:
		if sources, ok := v["MediaSources"].([]any); ok {
			visible := make([]any, 0, len(sources))
			for _, entry := range sources {
				if source, ok := entry.(map[string]any); ok {
					owner := asString(source["ItemId"])
					if owner != "" && owner != asString(v["Id"]) && !s.allowed(ctx, owner, "") {
						continue
					}
				}
				visible = append(visible, entry)
			}
			v["MediaSources"] = visible
		}
		for _, key := range []string{"Items", "SearchHints"} {
			if raw, ok := v[key]; ok {
				filtered, e := s.filterJSON(ctx, raw, true)
				if e != nil {
					return nil, e
				}
				v[key] = filtered
				if list, ok := filtered.([]any); ok {
					if original, ok := raw.([]any); ok && len(list) < len(original) {
						if old, exists := v["TotalRecordCount"]; exists {
							count := numeric(old) - int64(len(original)-len(list))
							if count < int64(len(list)) {
								count = int64(len(list))
							}
							v["TotalRecordCount"] = count
						}
					}
				}
			}
		}
		return v, nil
	}
	return data, nil
}
