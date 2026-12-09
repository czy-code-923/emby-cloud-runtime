package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type mediaStreamReference struct {
	Token  string `json:"t"`
	Device string `json:"d"`
	Host   string `json:"h"`
	Path   string `json:"p"`
	Source string `json:"s"`
	Until  int64  `json:"u"`
}

func companionSourcePath(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "http" && strings.EqualFold(u.Host, "jianwei-scheduler:8090") && strings.HasPrefix(u.Path, "/internal/source/")
}

func mediaDirectItem(uri *url.URL) string {
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 3 || !mediaID(parts[1]) {
		return ""
	}
	if parts[0] == "items" && parts[2] == "download" {
		return parts[1]
	}
	if parts[0] != "videos" && parts[0] != "audio" {
		return ""
	}
	// Music clients commonly use Universal even when the original codec is
	// playable. Managed cloud audio still resolves to the verified original
	// file; this does not enable Emby's transcoder or proxy its private STRM.
	if parts[0] == "audio" && parts[2] == "universal" {
		return parts[1]
	}
	for _, name := range []string{"stream", "original"} {
		if parts[2] == name {
			return parts[1]
		}
		for _, ext := range []string{"mkv", "mp4", "avi", "m4v", "ts", "m2ts", "mov", "flac", "mp3", "m4a", "aac", "wav", "ogg", "opus"} {
			if parts[2] == name+"."+ext {
				return parts[1]
			}
		}
	}
	return ""
}

func (a *App) streamReferenceURL(r *http.Request, uri *url.URL, id, source, extension string, audio bool) string {
	token, device, _ := mediaAuthFields(r, uri)
	if token == "" || !mediaID(id) || source == "" {
		return ""
	}
	if login, ok := a.store().MediaClientLogin(a.mediaTokenHash(token)); ok && login.DeviceID != "" {
		device = login.DeviceID
	}
	host := r.Header.Get("X-JW-Host")
	base := &url.URL{Scheme: "https", Host: host}
	if host == "" || base.Hostname() == "" || strings.ContainsAny(host, "/\\?#@\r\n") {
		return ""
	}
	switch strings.ToLower(extension) {
	case "mp4", "mkv", "avi", "m4v", "ts", "m2ts", "mov", "flac", "mp3", "m4a", "aac", "wav", "ogg", "opus":
	default:
		extension = "mkv"
	}
	path := "/Videos/" + id + "/stream." + strings.ToLower(extension)
	if audio {
		path = "/Audio/" + id + "/stream." + strings.ToLower(extension)
	}
	claim := mediaStreamReference{token, device, host, strings.ToLower(path), source, time.Now().Unix() + 6*3600}
	raw, _ := json.Marshal(claim)
	box, e := a.imageCipher()
	if e != nil {
		return ""
	}
	nonce := make([]byte, box.NonceSize())
	if _, e = io.ReadFull(rand.Reader, nonce); e != nil {
		return ""
	}
	sealed := box.Seal(nonce, nonce, raw, []byte("stream-only-v1"))
	base.Path = path
	base.RawQuery = url.Values{"Static": {"true"}, "MediaSourceId": {source}, "jw_stream": {base64.RawURLEncoding.EncodeToString(sealed)}}.Encode()
	return base.String()
}

func (a *App) restoreStreamReference(r *http.Request, uri *url.URL) error {
	ref := mediaQuery(uri.Query(), "jw_stream")
	if ref == "" {
		return nil
	}
	method := r.Header.Get("X-JW-Method")
	if method == "" {
		method = r.Method
	}
	if len(ref) > 8192 || (method != http.MethodGet && method != http.MethodHead) || mediaDirectItem(uri) == "" {
		return errors.New("invalid stream reference")
	}
	raw, e := base64.RawURLEncoding.DecodeString(ref)
	box, be := a.imageCipher()
	if e != nil || be != nil || len(raw) < box.NonceSize() {
		return errors.New("invalid stream reference")
	}
	plaintext, e := box.Open(nil, raw[:box.NonceSize()], raw[box.NonceSize():], []byte("stream-only-v1"))
	var claim mediaStreamReference
	now := time.Now().Unix()
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	if e != nil || json.Unmarshal(plaintext, &claim) != nil || claim.Until < now || claim.Until > now+6*3600+30 || claim.Path != path || !strings.EqualFold(claim.Host, r.Header.Get("X-JW-Host")) || claim.Source != mediaQuery(uri.Query(), "MediaSourceId") {
		return errors.New("expired or mismatched stream reference")
	}
	token, device, _ := mediaAuthFields(r, uri)
	if (token != "" && token != claim.Token) || (device != "" && device != claim.Device) {
		return errors.New("stream reference subject mismatch")
	}
	r.Header.Set("X-Emby-Token", claim.Token)
	if claim.Device != "" {
		r.Header.Set("X-Emby-Device-Id", claim.Device)
	}
	return nil
}

// Called after route/library filtering; preserve native IDs and per-user data.
func (a *App) projectCompanionStreamPaths(r *http.Request, uri *url.URL, data any, requested string) {
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, child := range x {
				walk(child)
			}
		case map[string]any:
			id := asString(x["Id"])
			if id == "" {
				id = requested
			}
			if sources, ok := x["MediaSources"].([]any); ok && mediaID(id) {
				for _, entry := range sources {
					if source, ok := entry.(map[string]any); ok && companionSourcePath(asString(source["Path"])) {
						source["Path"] = a.streamReferenceURL(r, uri, id, asString(source["Id"]), asString(source["Container"]), strings.EqualFold(asString(x["Type"]), "Audio"))
						// Clients must use the authorized public route, never a Docker probe URL.
						delete(source, "ProbePath")
						delete(source, "EncoderPath")
						delete(source, "ProbeProtocol")
					}
				}
				if companionSourcePath(asString(x["Path"])) {
					x["Path"] = ""
				}
			}
			for _, key := range []string{"Items", "SearchHints"} {
				if child, ok := x[key]; ok {
					walk(child)
				}
			}
		}
	}
	walk(data)
}
