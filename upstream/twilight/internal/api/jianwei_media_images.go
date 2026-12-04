package api

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Some image loaders omit api_key but keep the image tag returned by Emby.
// A capability restores only that user's credential for one image path/host;
// the ordinary gateway still verifies the session, device and library scope.
type mediaImageCapability struct {
	Token     string `json:"t"`
	Device    string `json:"d"`
	Host      string `json:"h"`
	Path      string `json:"p"`
	NativeTag string `json:"n"`
	Until     int64  `json:"u"`
}

var mediaImageCaps = struct {
	sync.Mutex
	items map[[32]byte]struct {
		tag   string
		until int64
	}
}{items: map[[32]byte]struct {
	tag   string
	until int64
}{}}

func mediaImagePath(uri *url.URL) string {
	path := strings.TrimPrefix(strings.ToLower(uri.Path), "/emby")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if (len(parts) != 4 && len(parts) != 5) || parts[0] != "items" || !mediaID(parts[1]) || parts[2] != "images" {
		return ""
	}
	switch parts[3] {
	case "primary", "thumb", "backdrop", "logo", "banner", "art":
	default:
		return ""
	}
	suffix := ""
	if len(parts) == 5 {
		index, err := strconv.Atoi(parts[4])
		if err != nil || index < 0 || index > 100 {
			return ""
		}
		if index > 0 {
			suffix = "/" + strconv.Itoa(index)
		}
	}
	return "/items/" + parts[1] + "/images/" + parts[3] + suffix
}

func (a *App) imageCipher() (cipher.AEAD, error) {
	secret := a.cfg().BotInternalSecret
	if len(secret) < 16 {
		return nil, errors.New("image capability unavailable")
	}
	key := sha256.Sum256([]byte("jianwei/image/v1\x00" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (a *App) imageCapabilityTag(token, device, host, path, native string) string {
	key := sha256.Sum256([]byte(token + "\x00" + device + "\x00" + host + "\x00" + path + "\x00" + native))
	now := time.Now().Unix()
	mediaImageCaps.Lock()
	if found, ok := mediaImageCaps.items[key]; ok && found.until > now+300 {
		mediaImageCaps.Unlock()
		return found.tag
	}
	mediaImageCaps.Unlock()
	capability := mediaImageCapability{token, device, host, path, native, now + 6*3600}
	raw, _ := json.Marshal(capability)
	box, err := a.imageCipher()
	if err != nil {
		return native
	}
	nonce := make([]byte, box.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return native
	}
	sealed := box.Seal(nonce, nonce, raw, []byte("image-only-v1"))
	tag := "jwimg_" + base64.RawURLEncoding.EncodeToString(sealed)
	mediaImageCaps.Lock()
	if len(mediaImageCaps.items) > 4096 {
		mediaImageCaps.items = map[[32]byte]struct {
			tag   string
			until int64
		}{}
	}
	mediaImageCaps.items[key] = struct {
		tag   string
		until int64
	}{tag, capability.Until}
	mediaImageCaps.Unlock()
	return tag
}

func (a *App) restoreImageCapability(r *http.Request, uri *url.URL) (string, error) {
	tag := mediaQuery(uri.Query(), "tag")
	if !strings.HasPrefix(tag, "jwimg_") {
		return "", nil
	}
	method := r.Header.Get("X-JW-Method")
	if method == "" {
		method = r.Method
	}
	path := mediaImagePath(uri)
	if path == "" || (method != http.MethodGet && method != http.MethodHead) || len(tag) > 4096 {
		return "", errors.New("invalid image capability")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(tag, "jwimg_"))
	if err != nil {
		return "", err
	}
	box, err := a.imageCipher()
	if err != nil || len(raw) < box.NonceSize() {
		return "", errors.New("invalid image capability")
	}
	plaintext, err := box.Open(nil, raw[:box.NonceSize()], raw[box.NonceSize():], []byte("image-only-v1"))
	if err != nil {
		return "", err
	}
	var claim mediaImageCapability
	if json.Unmarshal(plaintext, &claim) != nil || claim.Path != path || claim.Until < time.Now().Unix() || claim.Until > time.Now().Unix()+6*3600+30 {
		return "", errors.New("expired image capability")
	}
	token, device, _ := mediaAuthFields(r, uri)
	if token == "" {
		if !strings.EqualFold(claim.Host, r.Header.Get("X-JW-Host")) {
			return "", errors.New("image capability route mismatch")
		}
		if device != "" && device != claim.Device {
			return "", errors.New("image capability device mismatch")
		}
		r.Header.Set("X-Emby-Token", claim.Token)
		if claim.Device != "" {
			r.Header.Set("X-Emby-Device-Id", claim.Device)
		}
	}
	return claim.NativeTag, nil
}

func (a *App) signMediaImages(r *http.Request, uri *url.URL, data any) {
	token, device, _ := mediaAuthFields(r, uri)
	if token == "" {
		return
	}
	if login, ok := a.store().MediaClientLogin(a.mediaTokenHash(token)); ok && login.DeviceID != "" {
		device = login.DeviceID
	}
	host := r.Header.Get("X-JW-Host")
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, child := range x {
				walk(child)
			}
		case map[string]any:
			id := asString(x["Id"])
			kind := asString(x["Type"])
			imageMedia := false
			switch kind {
			case "Movie", "Episode", "Series", "Season", "MusicAlbum", "MusicArtist", "Audio", "BoxSet", "CollectionFolder", "UserView", "Folder", "UserRootFolder", "Playlist", "Video", "Photo", "PhotoAlbum", "Book", "Person", "Studio", "Genre", "MusicGenre":
				imageMedia = true
			}
			if mediaID(id) && imageMedia {
				if tags, ok := x["ImageTags"].(map[string]any); ok {
					for image, native := range tags {
						switch strings.ToLower(image) {
						case "primary", "thumb", "backdrop", "logo", "banner", "art":
						default:
							continue
						}
						path := "/items/" + strings.ToLower(id) + "/images/" + strings.ToLower(image)
						if asString(native) != "" {
							tags[image] = a.imageCapabilityTag(token, device, host, path, asString(native))
						}
					}
					if primary := tags["Primary"]; primary != nil {
						x["PrimaryImageTag"] = primary
					}
				}
				for _, pair := range [][3]string{{"SeriesPrimaryImageTag", "SeriesId", "primary"}, {"ParentPrimaryImageTag", "ParentPrimaryImageItemId", "primary"}, {"ParentThumbImageTag", "ParentThumbItemId", "thumb"}, {"ParentLogoImageTag", "ParentLogoItemId", "logo"}, {"ParentArtImageTag", "ParentArtItemId", "art"}} {
					parent := asString(x[pair[1]])
					native := asString(x[pair[0]])
					if mediaID(parent) && native != "" {
						x[pair[0]] = a.imageCapabilityTag(token, device, host, "/items/"+strings.ToLower(parent)+"/images/"+pair[2], native)
					}
				}
				for _, pair := range [][2]string{{"BackdropImageTags", "Id"}, {"ParentBackdropImageTags", "ParentBackdropItemId"}} {
					parent := asString(x[pair[1]])
					if tags, ok := x[pair[0]].([]any); ok && mediaID(parent) {
						for i, native := range tags {
							suffix := ""
							if i > 0 {
								suffix = "/" + strconv.Itoa(i)
							}
							tags[i] = a.imageCapabilityTag(token, device, host, "/items/"+strings.ToLower(parent)+"/images/backdrop"+suffix, asString(native))
						}
					}
				}
			}
			// People summaries use Type=Actor/Director and PrimaryImageTag rather
			// than the Person detail DTO's ImageTags. Sign the standard field too.
			if people, ok := x["People"].([]any); ok {
				for _, value := range people {
					person, ok := value.(map[string]any)
					if !ok {
						continue
					}
					pid, native := asString(person["Id"]), asString(person["PrimaryImageTag"])
					if mediaID(pid) && native != "" {
						tag := a.imageCapabilityTag(token, device, host, "/items/"+strings.ToLower(pid)+"/images/primary", native)
						person["PrimaryImageTag"] = tag
						person["ImageTags"] = map[string]any{"Primary": tag}
					}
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
