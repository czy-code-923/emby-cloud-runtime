package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (a *App) companionViewer(r *http.Request, uri *url.URL, uid string) string {
	token, _, _ := mediaAuthFields(r, uri)
	return companionViewerHash(uid, a.mediaTokenHash(token))
}

func companionViewerHash(uid, tokenHash string) string {
	mac := hmac.New(sha256.New, []byte(os.Getenv("JW_MEDIA_RESOLVER_SECRET")))
	mac.Write([]byte(uid + "\x00" + tokenHash))
	return hex.EncodeToString(mac.Sum(nil))
}

func companionCall(ctx context.Context, path string, body any, result any) error {
	endpoint, err := url.Parse(os.Getenv("JW_MEDIA_RESOLVER_URL"))
	if err != nil || endpoint.Host == "" {
		return io.EOF
	}
	endpoint.Path = "/internal/" + path
	endpoint.RawQuery = ""
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-JW-Resolver", os.Getenv("JW_MEDIA_RESOLVER_SECRET"))
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return io.EOF
	}
	if result == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
}

// Enrichment runs only after the existing identity and library filter. It adds
// verified resource sizes; native IDs, UserData and nonzero metadata stay intact.
func (a *App) enrichCompanionMedia(ctx context.Context, data any, requested ...string) {
	if os.Getenv("JW_MEDIA_RESOLVER_URL") == "" {
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	var collect func(any)
	collect = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, child := range x {
				collect(child)
			}
		case map[string]any:
			id := asString(x["Id"])
			kind := asString(x["Type"])
			if id == "" && len(requested) > 0 && x["MediaSources"] != nil {
				id = requested[0]
				kind = "Movie"
			}
			if mediaID(id) && (kind == "Movie" || kind == "Episode") && !seen[id] && len(ids) < 200 {
				ids = append(ids, id)
				seen[id] = true
			}
			if sources, ok := x["MediaSources"].([]any); ok {
				for _, entry := range sources {
					if source, ok := entry.(map[string]any); ok {
						owner := asString(source["ItemId"])
						if mediaID(owner) && !seen[owner] && len(ids) < 200 {
							ids = append(ids, owner)
							seen[owner] = true
						}
					}
				}
			}
			for _, key := range []string{"Items", "SearchHints"} {
				if child, ok := x[key]; ok {
					collect(child)
				}
			}
		}
	}
	collect(data)
	if len(ids) == 0 {
		return
	}
	type sourceInfo struct {
		Size      int64  `json:"size"`
		Extension string `json:"extension"`
		Available *bool  `json:"available"`
	}
	var result struct {
		Items map[string]struct {
			Size      int64                 `json:"size"`
			Extension string                `json:"extension"`
			Sources   map[string]sourceInfo `json:"sources"`
		} `json:"items"`
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if companionCall(callCtx, "media-info", map[string]any{"ids": ids}, &result) != nil {
		return
	}
	var apply func(any)
	apply = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, child := range x {
				apply(child)
			}
		case map[string]any:
			id := asString(x["Id"])
			if id == "" && len(requested) > 0 && x["MediaSources"] != nil {
				id = requested[0]
			}
			if info, ok := result.Items[id]; ok && info.Size > 0 {
				if numberValue(x["Size"]) <= 0 {
					x["Size"] = info.Size
				}
				if sources, ok := x["MediaSources"].([]any); ok {
					visible := make([]any, 0, len(sources))
					hidden := false
					for _, source := range sources {
						if s, ok := source.(map[string]any); ok {
							details, found := info.Sources[asString(s["Id"])]
							if owner, ok := result.Items[asString(s["ItemId"])]; ok {
								if alternative, exists := owner.Sources[asString(s["Id"])]; exists {
									details, found = alternative, true
								}
							}
							if found && details.Available != nil && !*details.Available {
								hidden = true
								continue
							}
							if !found && len(sources) > 1 {
								visible = append(visible, source)
								continue
							}
							if !found {
								details = sourceInfo{Size: info.Size, Extension: info.Extension}
							}
							if numberValue(s["Size"]) <= 0 {
								s["Size"] = details.Size
							}
							if asString(s["Container"]) == "" || asString(s["Container"]) == "strm" {
								s["Container"] = details.Extension
							}
						}
						visible = append(visible, source)
					}
					x["MediaSources"] = visible
					if hidden && len(visible) > 0 {
						if first, ok := visible[0].(map[string]any); ok && numberValue(first["Size"]) > 0 {
							x["Size"] = first["Size"]
						}
					}
				}
				if tags, ok := x["ImageTags"].(map[string]any); ok && x["PrimaryImageTag"] == nil {
					x["PrimaryImageTag"] = tags["Primary"]
				}
			}
			for _, key := range []string{"Items", "SearchHints"} {
				if child, ok := x[key]; ok {
					apply(child)
				}
			}
		}
	}
	apply(data)
}

func numberValue(value any) float64 {
	switch n := value.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	}
	return 0
}

var companionEventSlots = make(chan struct{}, 16)

func (a *App) companionPlaybackEvent(r *http.Request, uri *url.URL, uid string) map[string]string {
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	event := map[string]string{"/sessions/playing": "start", "/sessions/playing/progress": "progress", "/sessions/playing/stopped": "stop"}[path]
	if r.Method != http.MethodPost || event == "" || r.Body == nil || os.Getenv("JW_MEDIA_RESOLVER_URL") == "" {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil || len(raw) > 64<<10 {
		return nil
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil || !mediaID(asString(body["ItemId"])) {
		return nil
	}
	return map[string]string{"viewer": a.companionViewer(r, uri, uid), "item_id": asString(body["ItemId"]), "event": event}
}

func sendCompanionPlayback(body map[string]string) {
	if body == nil {
		return
	}
	select {
	case companionEventSlots <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-companionEventSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = companionCall(ctx, "playback", body, nil)
	}()
}
