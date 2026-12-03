package store

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Service rights apply to additional libraries on the same Emby instance. They
// never change the main membership expiry or turn an ordinary user into white.
type MemberService struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Title           string   `json:"title,omitempty"`
	Enabled         bool     `json:"enabled"`
	LibraryIDs      []string `json:"library_ids"`
	Lines           []string `json:"lines"`
	RegisterEnabled bool     `json:"register_enabled"`
	RenewEnabled    bool     `json:"renew_enabled"`
	Days            int      `json:"days"`
	PointsEnabled   bool     `json:"points_enabled"`
	Points          int      `json:"points"`
}
type ServiceState struct {
	Revision        int64                            `json:"revision"`
	GrantRevision   int64                            `json:"grant_revision,omitempty"`
	Items           []MemberService                  `json:"items"`
	Grants          map[int64]map[string]int64       `json:"grants,omitempty"`
	LibraryBaseline map[int64]ServiceLibraryBaseline `json:"library_baseline,omitempty"`
}
type ServiceLibraryBaseline struct {
	All bool     `json:"all"`
	IDs []string `json:"ids"`
}

var serviceIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

func serviceIDValid(id string) bool {
	return serviceIDPattern.MatchString(id) && id != "normal" && id != "admin" && id != "whitelist"
}
func FullMediaAccess(u User, now int64) bool {
	return u.Role == RoleAdmin || u.Role == RoleWhitelist && (u.WhitelistUntil == 0 || u.WhitelistUntil > now)
}
func ServiceTitle(v MemberService) string {
	if v.Title != "" {
		return v.Title
	}
	switch v.ID {
	case "music":
		return "音乐用户"
	case "audiobooks":
		return "小说用户"
	case "white-cinema":
		return "专属影视用户"
	}
	return v.Name + "用户"
}
func defaultMemberServices() []MemberService {
	return []MemberService{{ID: "music", Name: "见微音乐", Days: 30}, {ID: "audiobooks", Name: "见微有声小说", Days: 30}, {ID: "white-cinema", Name: "见微白名单影视", Days: 30}}
}
func (s *Store) Services() ServiceState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.state.Services
	v.Items = append([]MemberService{}, v.Items...)
	if len(v.Items) == 0 {
		v.Items = defaultMemberServices()
	}
	for i := range v.Items {
		v.Items[i].Title = ServiceTitle(v.Items[i])
		v.Items[i].LibraryIDs = append([]string{}, v.Items[i].LibraryIDs...)
		v.Items[i].Lines = append([]string{}, v.Items[i].Lines...)
	}
	v.Grants = nil
	v.LibraryBaseline = nil
	return v
}
func (s *Store) ServiceGrants(uid int64) map[string]int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]int64{}
	for id, end := range s.state.Services.Grants[uid] {
		out[id] = end
	}
	return out
}
func ServiceAccess(u User, v MemberService, until, now int64) bool {
	if !u.Active || u.MembershipRestricted || u.EmbyID == "" || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled {
		return false
	}
	return FullMediaAccess(u, now) || v.Enabled && (until > now || until < 0)
}
func validateMemberServices(items []MemberService) error {
	if len(items) < 3 || len(items) > 24 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	titles := map[string]bool{}
	hosts := map[string]bool{}
	for _, v := range items {
		title := strings.ToLower(strings.TrimSpace(ServiceTitle(v)))
		if titles[title] || title == "管理员" || title == "白名单" || title == "白名单用户" || title == "普通用户" || title == "admin" || title == "administrator" || title == "whitelist" {
			return fmt.Errorf("独立身份称号不能重复或冒用管理员、白名单及普通用户")
		}
		titles[title] = true
		if !serviceIDValid(v.ID) || seen[v.ID] || strings.TrimSpace(v.Name) == "" || len(v.Name) > 120 || strings.ContainsAny(v.Name, "\r\n") || len(v.Title) > 120 || strings.ContainsAny(v.Title, "\r\n") || len(v.LibraryIDs) > 64 || len(v.Lines) > 16 || v.Days < 1 || v.Days > 3650 || v.Points < 0 || v.Points > 10000000 {
			return ErrInvalid
		}
		seen[v.ID] = true
		if v.Enabled && len(v.LibraryIDs) == 0 {
			return fmt.Errorf("启用服务前请选择对应Emby媒体库")
		}
		if v.PointsEnabled && (!v.Enabled || v.Points < 1) {
			return fmt.Errorf("积分商品需要已启用服务和正整数价格")
		}
		libraries := map[string]bool{}
		for _, id := range v.LibraryIDs {
			if id == "" || len(id) > 128 || strings.ContainsAny(id, "/\\ \t\r\n") || libraries[id] {
				return fmt.Errorf("媒体库ID无效或在同一身份内重复")
			}
			libraries[id] = true
		}
		for _, raw := range v.Lines {
			u, e := url.Parse(raw)
			if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || u.Port() != "" && u.Port() != "443" || hosts[strings.ToLower(u.Hostname())] {
				return fmt.Errorf("独立服务线路必须为不重复的HTTPS域名")
			}
			hosts[strings.ToLower(u.Hostname())] = true
		}
	}
	for _, id := range []string{"music", "audiobooks", "white-cinema"} {
		if !seen[id] {
			return ErrInvalid
		}
	}
	if len(hosts) > 60 {
		return fmt.Errorf("独立身份最多配置60条播放线路")
	}
	return nil
}

// Validation errors contain only fixed messages, safe for admin forms.
func ValidateMemberServices(items []MemberService) error { return validateMemberServices(items) }

func (s *Store) serviceShopEligibleLocked(u User, p ShopProduct, now int64) bool {
	v, exists := s.serviceLocked(p.ServiceID)
	if !exists || !v.Enabled || !u.Active || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled || FullMediaAccess(u, now) {
		return false
	}
	end := s.state.Services.Grants[u.UID][v.ID]
	if u.EmbyID == "" && !u.PendingEmby && u.EmbyGrantLocked {
		return false
	}
	return p.Kind == 1 && v.RegisterEnabled && end == 0 || p.Kind == 2 && v.RenewEnabled && end > 0 && (u.EmbyID != "" || u.PendingEmby && u.MainMembershipMissing)
}

func (s *Store) SaveServices(items []MemberService, revision int64) error {
	if e := validateMemberServices(items); e != nil {
		return e
	}
	items = append([]MemberService{}, items...)
	for i := range items {
		items[i].LibraryIDs = append([]string{}, items[i].LibraryIDs...)
		items[i].Lines = append([]string{}, items[i].Lines...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.Services.Revision != revision {
			return ErrConflict
		}
		kept := map[string]bool{}
		for _, v := range items {
			kept[v.ID] = true
		}
		for _, old := range s.state.Services.Items {
			if kept[old.ID] {
				continue
			}
			for _, g := range s.state.Services.Grants {
				if g[old.ID] != 0 {
					return fmt.Errorf("身份已有权益记录，请停用而非删除")
				}
			}
			for _, r := range s.state.RegCodes {
				if r.ServiceID == old.ID {
					return fmt.Errorf("身份已有卡码，请停用而非删除")
				}
			}
			for _, p := range s.state.Shop.Products {
				if p.ServiceID == old.ID {
					return fmt.Errorf("身份已有商品，请停用而非删除")
				}
			}
			for _, o := range s.state.ShopOrders {
				if o.Product.ServiceID == old.ID {
					return fmt.Errorf("身份已有订单，请停用而非删除")
				}
			}
		}
		s.state.Services.Items = items
		s.state.Services.Revision++
		return nil
	})
}
func (s *Store) serviceLocked(id string) (MemberService, bool) {
	for _, v := range s.state.Services.Items {
		if v.ID == id {
			return v, true
		}
	}
	return MemberService{}, false
}
func (s *Store) ConsumeServiceCode(uid, tgID int64, code string, now int64) (User, error) {
	return s.ConsumeServiceCodeWithCapacity(uid, tgID, code, now, -1, false)
}
func (s *Store) ConsumeServiceCodeWithCapacity(uid, tgID int64, code string, now int64, limit int, countActive bool) (User, error) {
	u, _, e := s.ConsumeRegCodeAndUpdateUser(code, uid, tgID, func(u *User, r RegCode) error {
		v, ok := s.serviceLocked(r.ServiceID)
		if !ok || !v.Enabled || !u.Active || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled || r.Days < 1 || r.Days > 3650 {
			return ErrEmbyRequired
		}
		if r.Type != 1 && r.Type != 2 {
			return ErrInvalid
		}
		end := s.state.Services.Grants[uid][v.ID]
		if FullMediaAccess(*u, now) {
			return fmt.Errorf("管理员或有效白名单已包含此服务，无需重复兑换")
		}
		if r.Type == 1 && end != 0 {
			return fmt.Errorf("此服务已开通，请使用对应续期码")
		}
		if r.Type == 2 && end == 0 {
			return fmt.Errorf("请先使用此服务的注册码")
		}
		if r.Type == 1 && !v.RegisterEnabled || r.Type == 2 && !v.RenewEnabled {
			return fmt.Errorf("该身份的注册或续期入口已关闭")
		}
		if u.EmbyID == "" && !u.PendingEmby {
			if u.EmbyGrantLocked {
				return ErrGrantLocked
			}
			if limit > 0 && s.embyOccupancyLocked(EmbyOccupancyOptions{ExcludeUID: uid, ExcludeRegCode: code, CountActiveUsers: countActive}) >= limit {
				return ErrEmbyCapacityReached
			}
			u.MainMembershipMissing = true
			u.PendingServiceID = v.ID
			u.PendingEmby = true
			days := 0
			u.PendingEmbyDays = &days
			u.PendingEmbyGrantedAt = now
			u.ExpiredAt = now
			u.RegistrationSource = "service"
			u.RegistrationCode = code
			u.EmbyGrantLocked = true
		}
		if s.state.Services.Grants == nil {
			s.state.Services.Grants = map[int64]map[string]int64{}
		}
		if s.state.Services.Grants[uid] == nil {
			s.state.Services.Grants[uid] = map[string]int64{}
		}
		next := max(end, now) + int64(r.Days)*86400
		if next > now+30*365*86400 {
			return ErrInvalid
		}
		s.state.Services.Grants[uid][v.ID] = next
		s.state.Services.GrantRevision++
		s.state.Finance.ensure()
		s.state.Finance.Revision++
		sourceID := "code:" + code
		s.state.Finance.Sources[sourceID] = EntitlementSource{ID: sourceID, UID: uid, ServiceID: v.ID, Before: end, After: next, At: now, Sequence: s.state.Finance.Revision, Kind: "service_code"}
		return nil
	})
	return u, e
}
func (s *Store) ServicePointsProduct(u User, sku string, now int64) (ShopProduct, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.servicePointsProductLocked(u, sku, now)
}
func (s *Store) servicePointsProductLocked(u User, sku string, now int64) (ShopProduct, int, error) {
	if s.state.Shop.CatalogUnified {
		return ShopProduct{}, 0, ErrInvalid
	}
	id := strings.TrimPrefix(sku, "svc-")
	v, ok := s.serviceLocked(id)
	if !ok || sku == id || !v.Enabled || !v.PointsEnabled || v.Points <= 0 || !u.Active || u.RebindingInProgress || u.EmbyDisabled && !u.EmbyAutoDisabled || FullMediaAccess(u, now) {
		return ShopProduct{}, 0, ErrInvalid
	}
	kind := 1
	if s.state.Services.Grants[u.UID][id] != 0 {
		kind = 2
	}
	if kind == 1 && !v.RegisterEnabled || kind == 2 && (!v.RenewEnabled || u.EmbyID == "" && !(u.PendingEmby && u.MainMembershipMissing)) {
		return ShopProduct{}, 0, ErrInvalid
	}
	return ShopProduct{ID: "points-" + sku, Name: v.Name + "权益卡", ServiceID: id, Kind: kind, Days: v.Days, Stock: -1, Enabled: true}, v.Points, nil
}
func (s *Store) HasServiceAccess(u User, now int64) bool {
	cfg := s.Services()
	grants := s.ServiceGrants(u.UID)
	for _, v := range cfg.Items {
		if ServiceAccess(u, v, grants[v.ID], now) {
			return true
		}
	}
	return false
}

// Service configuration is finite and versioned; import rejects malformed or
// unexpectedly large grants rather than silently expanding library access.
func validateServiceState(v ServiceState) error {
	if v.Revision < 0 || v.GrantRevision < 0 || len(v.Grants) > 100000 {
		return ErrInvalid
	}
	if len(v.Items) > 0 {
		if e := validateMemberServices(v.Items); e != nil {
			return e
		}
	}
	for uid, grants := range v.Grants {
		if uid <= 0 || len(grants) > 24 {
			return ErrInvalid
		}
		for id, end := range grants {
			known := false
			for _, item := range v.Items {
				known = known || item.ID == id
			}
			if !serviceIDValid(id) || !known || end < 0 || end > time.Now().AddDate(30, 0, 0).Unix() {
				return ErrInvalid
			}
		}
	}
	if len(v.LibraryBaseline) > 100000 {
		return ErrInvalid
	}
	for uid, baseline := range v.LibraryBaseline {
		if uid <= 0 || len(baseline.IDs) > 512 {
			return ErrInvalid
		}
		for _, id := range baseline.IDs {
			if id == "" || len(id) > 128 {
				return ErrInvalid
			}
		}
	}
	return nil
}

func (s *Store) ServiceBaseline(uid int64) (ServiceLibraryBaseline, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.state.Services.LibraryBaseline[uid]
	v.IDs = append([]string{}, v.IDs...)
	return v, ok
}
func (s *Store) RememberServiceBaseline(uid int64, all bool, ids []string) error {
	ids = append([]string{}, ids...)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if _, ok := s.state.Users[uid]; !ok {
			return ErrNotFound
		}
		if _, ok := s.state.Services.LibraryBaseline[uid]; ok {
			return errNoChange
		}
		if len(ids) > 512 {
			return ErrInvalid
		}
		if s.state.Services.LibraryBaseline == nil {
			s.state.Services.LibraryBaseline = map[int64]ServiceLibraryBaseline{}
		}
		s.state.Services.LibraryBaseline[uid] = ServiceLibraryBaseline{All: all, IDs: ids}
		return nil
	})
}

func (s *Store) refundServiceSourceLocked(o *ShopOrder, source EntitlementSource, now int64) error {
	end := s.state.Services.Grants[o.UID][source.ServiceID]
	latest := source
	for _, v := range s.state.Finance.Sources {
		if v.UID == o.UID && v.ServiceID == source.ServiceID && v.RevokedAt == 0 && v.Sequence > latest.Sequence {
			latest = v
		}
	}
	if end != latest.After {
		return ErrConflict
	}
	remaining := max(int64(0), source.After-source.Offset-max(max(source.Before-source.Offset, source.At), now))
	if remaining > int64(o.Product.Days)*86400 {
		return ErrConflict
	}
	for id, v := range s.state.Finance.Sources {
		if v.UID == o.UID && v.ServiceID == source.ServiceID && v.RevokedAt == 0 && v.Sequence > source.Sequence && v.Kind != "refund" {
			v.Offset += remaining
			s.state.Finance.Sources[id] = v
		}
	}
	s.state.Services.Grants[o.UID][source.ServiceID] = max(now, end-remaining)
	s.state.Services.GrantRevision++
	u := s.state.Users[o.UID]
	if u.EmbyID == "" && u.MainMembershipMissing {
		anyActive := false
		for _, until := range s.state.Services.Grants[u.UID] {
			anyActive = anyActive || until > now
		}
		if !anyActive {
			u.PendingEmby = false
			u.PendingEmbyDays = nil
			u.PendingServiceID = ""
			s.state.Users[u.UID] = u
		}
	}
	source.RevokedAt = now
	source.RefundSeconds = remaining
	s.state.Finance.Sources[source.ID] = source
	s.state.Finance.Revision++
	refundID := "refund:" + o.ID
	s.state.Finance.Sources[refundID] = EntitlementSource{ID: refundID, UID: o.UID, ServiceID: source.ServiceID, Before: end, After: s.state.Services.Grants[o.UID][source.ServiceID], At: now, Sequence: s.state.Finance.Revision, Kind: "refund"}
	return nil
}
