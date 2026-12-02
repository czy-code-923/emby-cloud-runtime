package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Emby accepts a single ParentId. Query each selected root with the original
// user token, then merge before applying the client's pagination. Filtering only
// the already paginated global page would silently lose permitted results.
func mediaQuery(q url.Values, key string) string {
	for k, v := range q {
		if strings.EqualFold(k, key) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}
func setMediaQuery(q url.Values, key, value string) {
	for k := range q {
		if strings.EqualFold(k, key) {
			q.Del(k)
		}
	}
	q.Set(key, value)
}
func (s *mediaRouteScope) serveCollection(w http.ResponseWriter, r *http.Request, uri *url.URL) {
	q := uri.Query()
	start, limit := 0, 100
	if v := mediaQuery(q, "StartIndex"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 {
			fail(w, 400, "分页参数无效")
			return
		}
		start = n
	}
	if v := mediaQuery(q, "Limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 {
			fail(w, 400, "分页参数无效")
			return
		}
		limit = n
	}
	if start > 2000 || limit > 2000 || start+limit > 2000 {
		fail(w, 400, "请按媒体库分页浏览，每次最多读取2000条")
		return
	}
	roots := make([]string, 0, len(s.roots))
	for id := range s.roots {
		roots = append(roots, id)
	}
	sort.Strings(roots)
	latest := strings.HasSuffix(strings.ToLower(uri.Path), "/latest")
	sortBy := mediaQuery(q, "SortBy")
	order := mediaQuery(q, "SortOrder")
	if sortBy == "" {
		sortBy = "SortName"
		if latest {
			sortBy = "DateCreated"
			order = "Descending"
		}
	}
	setMediaQuery(q, "SortBy", sortBy)
	setMediaQuery(q, "SortOrder", order)
	setMediaQuery(q, "StartIndex", "0")
	setMediaQuery(q, "Limit", strconv.Itoa(max(1, start+limit)))
	setMediaQuery(q, "EnableTotalRecordCount", "true")
	all := []map[string]any{}
	total := int64(0)
	bytesLeft := 16 << 20
	seen := map[string]bool{}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, root := range roots {
		setMediaQuery(q, "ParentId", root)
		endpoint, e := s.a.validatedEmbyEndpoint(uri.Path + "?" + q.Encode())
		if e != nil {
			fail(w, 503, "媒体服务不可用")
			return
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if e != nil {
			fail(w, 502, "媒体库请求失败")
			return
		}
		req.Header.Set("X-Emby-Token", s.token)
		// UserId and client identity remain those of the caller. The controller's
		// administrative API key is deliberately never used for scoped reads.
		for _, key := range []string{"X-Emby-Authorization", "Authorization", "X-Emby-Client", "X-Emby-Device-Id"} {
			if v := r.Header.Get(key); v != "" {
				req.Header.Set(key, v)
			}
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			fail(w, 502, "媒体库暂不可读取")
			return
		}
		if resp.StatusCode == 403 || resp.StatusCode == 404 {
			resp.Body.Close()
			continue
		}
		raw, e := io.ReadAll(io.LimitReader(resp.Body, int64(bytesLeft)+1))
		resp.Body.Close()
		bytesLeft -= len(raw)
		if e != nil || bytesLeft < 0 || resp.StatusCode != 200 {
			fail(w, 502, "媒体库暂不可读取，请按媒体库分别浏览")
			return
		}
		var page struct {
			Items            []map[string]any
			TotalRecordCount int64
		}
		var list []map[string]any
		if latest {
			if json.Unmarshal(raw, &list) != nil {
				fail(w, 502, "媒体库响应无效")
				return
			}
			page.Items = list
			page.TotalRecordCount = int64(len(list))
		} else if json.Unmarshal(raw, &page) != nil {
			fail(w, 502, "媒体库响应无效")
			return
		}
		total += page.TotalRecordCount
		for _, item := range page.Items {
			id := asString(item["Id"])
			if id != "" && !seen[id] && s.allowed(ctx, id, asString(item["ParentId"])) {
				seen[id] = true
				all = append(all, item)
			}
		}
	}
	fields := strings.Split(sortBy, ",")
	orders := strings.Split(order, ",")
	sort.SliceStable(all, func(i, j int) bool {
		for k, field := range fields {
			a, b := mediaSortValue(all[i], field), mediaSortValue(all[j], field)
			if a == b {
				continue
			}
			descending := len(orders) > 0 && strings.EqualFold(strings.TrimSpace(orders[min(k, len(orders)-1)]), "Descending")
			if descending {
				return a > b
			}
			return a < b
		}
		return asString(all[i]["Id"]) < asString(all[j]["Id"])
	})
	end := min(len(all), start+limit)
	page := []map[string]any{}
	if start < end {
		page = all[start:end]
	}
	// The merged home/latest path bypasses ModifyResponse. Enrich only the
	// already authorized page, with the same original user and media identity.
	visible := make([]any, len(page))
	for i, item := range page {
		visible[i] = item
	}
	s.a.enrichCompanionMedia(r.Context(), visible)
	s.a.projectCompanionStreamPaths(r, uri, visible, "")
	s.a.signMediaImages(r, uri, visible)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	if latest {
		_ = json.NewEncoder(w).Encode(page)
	} else {
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": page, "TotalRecordCount": total, "StartIndex": start})
	}
}
func mediaSortValue(item map[string]any, field string) string {
	field = strings.TrimSpace(field)
	var value any
	for key, v := range item {
		if strings.EqualFold(key, field) {
			value = v
			break
		}
	}
	if value == nil {
		if user, ok := item["UserData"].(map[string]any); ok {
			for key, v := range user {
				if strings.EqualFold(key, field) {
					value = v
					break
				}
			}
		}
	}
	if value == nil && strings.EqualFold(field, "SortName") {
		value = item["Name"]
	}
	switch v := value.(type) {
	case float64:
		return fmt.Sprintf("%024.6f", v)
	case string:
		return strings.ToLower(v)
	}
	return ""
}
