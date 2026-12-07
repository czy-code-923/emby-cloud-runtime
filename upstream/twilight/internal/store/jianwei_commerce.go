package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type ShopProduct struct {
	Sale               ShopSale `json:"sale,omitempty"`
	SaleActive         bool     `json:"sale_active,omitempty"`
	OriginalPriceCents int64    `json:"original_price_cents,omitempty"`
	CatalogID          string   `json:"catalog_id,omitempty"`
	WhitelistAction    string   `json:"whitelist_action,omitempty"`
	PointsEnabled      bool     `json:"points_enabled,omitempty"`
	PointsPrice        int      `json:"points_price,omitempty"`
	ServiceID          string   `json:"service_id,omitempty"`
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Kind               int      `json:"kind"` // 1 registration, 2 renewal. Whitelist is not sold implicitly.
	Days               int      `json:"days"`
	PriceCents         int64    `json:"price_cents"`
	Enabled            bool     `json:"enabled"`
	Stock              int      `json:"stock"` // -1 unlimited; otherwise includes pending reservations.
	Recommendation     string   `json:"recommendation,omitempty"`
}

func ValidShopProductDays(p ShopProduct) bool {
	return p.Days >= 1 && p.Days <= 3650 || p.ServiceID == "" && p.Kind == 3 && p.Days == -1
}

// An identity-only Telegram profile uses ExpiredAt=-1 without owning any media
// entitlement. It must still be able to buy its first whitelist registration.
func ShopPurchaseProtected(u User) bool {
	return u.Role == RoleAdmin || u.Role == RoleWhitelist && u.WhitelistUntil == 0 || OrdinaryMembershipPermanent(u)
}

type ShopSettings struct {
	CatalogUnified    bool               `json:"catalog_unified,omitempty"`
	LegacyAliases     map[string]string  `json:"legacy_aliases,omitempty"`
	LegacyPointsPlans []LegacyPointsPlan `json:"legacy_points_plans,omitempty"`
	Channels          []PaymentChannel   `json:"channels,omitempty"`
	DefaultChannel    string             `json:"default_channel,omitempty"`
	DonationQR        string             `json:"donation_qr,omitempty"`
	Revision          int64              `json:"revision"`
	Enabled           bool               `json:"enabled"`
	Instructions      string             `json:"instructions"`
	ReceivingAccount  string             `json:"receiving_account"`
	Channel           string             `json:"channel"`
	Products          []ShopProduct      `json:"products"`
}
type PaymentChannel struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Enabled      bool   `json:"enabled"`
	Account      string `json:"account"`
	Instructions string `json:"instructions"`
	QRURL        string `json:"qr_url"`
	Version      int64  `json:"version"`
}
type ShopOrder struct {
	AdminArchivedAt       int64           `json:"admin_archived_at,omitempty"`
	AdminNotified         map[int64]int64 `json:"admin_notified,omitempty"`
	AdminNotifyLeaseUntil int64           `json:"admin_notify_lease_until,omitempty"`
	EntitlementSourceID   string          `json:"entitlement_source_id,omitempty"`
	NotifiedStatus        string          `json:"notified_status,omitempty"`
	NotifiedAt            int64           `json:"notified_at,omitempty"`
	NotifyLeaseUntil      int64           `json:"notify_lease_until,omitempty"`
	PaymentQR             string          `json:"payment_qr,omitempty"`
	PaymentKind           string          `json:"payment_kind,omitempty"`
	PaymentSecretCipher   string          `json:"payment_secret_cipher,omitempty"`
	PointsCost            int             `json:"points_cost,omitempty"`
	ID                    string          `json:"id"`
	UID                   int64           `json:"uid"`
	Revision              int64           `json:"revision"`
	RequestKey            string          `json:"request_key"`
	Product               ShopProduct     `json:"product"`
	Channel               string          `json:"channel"`
	ReceivingAccount      string          `json:"receiving_account"`
	Instructions          string          `json:"instructions"`
	Status                string          `json:"status"`
	CreatedAt             int64           `json:"created_at"`
	UpdatedAt             int64           `json:"updated_at"`
	PayBefore             int64           `json:"pay_before"`
	CapacityReserved      bool            `json:"capacity_reserved"`
	Note                  string          `json:"note,omitempty"`
	PaymentProof          string          `json:"payment_proof,omitempty"`
	ProofUploads          int             `json:"proof_uploads,omitempty"`
	ReceiptKind           string          `json:"receipt_kind,omitempty"`
	AdminNote             string          `json:"admin_note,omitempty"`
	ReceiptHash           string          `json:"receipt_hash,omitempty"`
	ReceivedCents         int64           `json:"received_cents,omitempty"`
	PaidAt                int64           `json:"paid_at,omitempty"`
	CheckedBy             int64           `json:"checked_by,omitempty"`
	CodeKey               string          `json:"code_key,omitempty"`
	CodeCipher            string          `json:"code_cipher,omitempty"`
	RefundReference       string          `json:"refund_reference,omitempty"`
	RefundAt              int64           `json:"refund_at,omitempty"`
	RedeemedAt            int64           `json:"redeemed_at,omitempty"`
}

func (s *Store) ShopConfiguration() ShopSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := s.state.Shop
	v.LegacyPointsPlans = s.legacyPointsPlansLocked()
	// Empty installations expose a JSON array, never null. Both catalogue
	// editors and snapshots can legitimately have no products yet.
	v.Products = append([]ShopProduct{}, v.Products...)
	v.Channels = append([]PaymentChannel{}, v.Channels...)
	if len(v.Products) == 0 && !v.Enabled && v.Revision == 0 {
		for _, days := range []int{30, 90, 365} {
			for _, kind := range []int{1, 2, 3} {
				name := map[int]string{1: "注册卡", 2: "续期卡", 3: "限期白名单卡"}[kind]
				v.Products = append(v.Products, ShopProduct{ID: fmt.Sprintf("card-%d-%d", kind, days), Name: fmt.Sprintf("%s · %d天", name, days), Kind: kind, Days: days, PriceCents: 0, Stock: -1, Enabled: false})
			}
		}
	}
	if len(v.Channels) == 0 && !v.Enabled && v.Channel == "" && v.Revision == 0 {
		v.DefaultChannel = "alipay_phrase"
		for _, item := range []struct{ id, name string }{{"alipay_phrase", "支付宝口令"}, {"alipay_qr", "支付宝个人静态码"}, {"wechat_qr", "微信个人静态码"}} {
			v.Channels = append(v.Channels, PaymentChannel{ID: item.id, Kind: item.id, Name: item.name, Version: 1})
		}
	}
	return v
}
func (s *Store) SaveShopConfiguration(settings ShopSettings, expected int64) error {
	if settings.LegacyPointsPlans != nil && !validLegacyPointsPlans(settings.LegacyPointsPlans) {
		return ErrInvalid
	}
	if len(settings.Products) > 128 || len(settings.Instructions) > 4000 || len(settings.ReceivingAccount) > 100 || len(settings.Channel) > 60 {
		return ErrInvalid
	}
	ids := map[string]bool{}
	readyProduct := false
	for _, p := range settings.Products {
		if !validShopSale(p) {
			return ErrInvalid
		}
		if p.CatalogID != "" || !validProductCommerce(p) || p.ID == "" || len(p.ID) > 40 || ids[p.ID] || strings.TrimSpace(p.Name) == "" || len(p.Name) > 120 || len(p.Recommendation) > 720 || !ValidShopProductDays(p) || p.PriceCents < 0 || (p.Enabled && p.PriceCents < 1) || p.PriceCents > 10000000 || (p.Kind != 1 && p.Kind != 2 && p.Kind != 3) || p.Stock < -1 {
			return ErrInvalid
		}
		ids[p.ID] = true
		if p.Enabled && p.PriceCents > 0 {
			readyProduct = true
		}
	}
	if len(settings.Channels) > 8 {
		return ErrInvalid
	}
	channels := map[string]bool{}
	ready := false
	for _, c := range settings.Channels {
		if c.ID == "" || channels[c.ID] || len(c.ID) > 40 || len(c.Name) > 80 || len(c.Account) > 100 || len(c.Instructions) > 4000 || len(c.QRURL) > 1000 || (c.Kind != "alipay_phrase" && c.Kind != "alipay_qr" && c.Kind != "wechat_qr") {
			return ErrInvalid
		}
		if settings.Enabled && c.Enabled && (strings.TrimSpace(c.Account) == "" || strings.TrimSpace(c.Instructions) == "" || (c.Kind != "alipay_phrase" && c.QRURL == "")) {
			return ErrInvalid
		}
		channels[c.ID] = true
		if c.Enabled && strings.TrimSpace(c.Account) != "" && strings.TrimSpace(c.Instructions) != "" && (c.Kind == "alipay_phrase" || c.QRURL != "") {
			if settings.DefaultChannel == c.ID {
				ready = true
			}
		}
	}
	if settings.Enabled && len(settings.Channels) > 0 && !ready {
		return ErrInvalid
	}
	if settings.Enabled && ((!ready && (strings.TrimSpace(settings.Instructions) == "" || strings.TrimSpace(settings.Channel) == "" || strings.TrimSpace(settings.ReceivingAccount) == "")) || !readyProduct) {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mutateAndSaveLocked(func() error {
		if s.state.Shop.Revision != expected {
			return ErrConflict
		}
		for _, p := range settings.Products {
			if p.ServiceID == "" {
				continue
			}
			service, exists := s.serviceLocked(p.ServiceID)
			if !serviceIDValid(p.ServiceID) || p.Kind == 3 || (p.Enabled || p.PointsEnabled) && (!exists || !service.Enabled || p.Kind == 1 && !service.RegisterEnabled || p.Kind == 2 && !service.RenewEnabled) {
				return ErrInvalid
			}
		}
		settings.Revision = expected + 1
		// Migration bookkeeping is server-owned, including for old clients.
		settings.CatalogUnified = s.state.Shop.CatalogUnified
		settings.LegacyAliases = s.state.Shop.LegacyAliases
		if s.state.Shop.LegacyPointsPlans == nil && sameLegacyPointsPlans(settings.LegacyPointsPlans, s.legacyPointsPlansLocked()) {
			settings.LegacyPointsPlans = nil
		}
		if settings.LegacyPointsPlans == nil {
			settings.LegacyPointsPlans = cloneSlice(s.state.Shop.LegacyPointsPlans)
		} else {
			settings.LegacyPointsPlans = cloneSlice(settings.LegacyPointsPlans)
		}
		settings.Products = cloneSlice(settings.Products)
		settings.Channels = cloneSlice(settings.Channels)
		s.state.Shop = settings
		return nil
	})
}
func (s *Store) ShopOrders(uid int64, admin bool) []ShopOrder {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []ShopOrder{}
	for _, o := range s.state.ShopOrders {
		if admin || o.UID == uid {
			items = append(items, o)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt == items[j].CreatedAt {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt > items[j].CreatedAt
	})
	return items
}
func (s *Store) ShopOrder(id string) (ShopOrder, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.state.ShopOrders[id]
	return v, ok
}
func orderReserves(o ShopOrder, now int64) bool {
	return o.CapacityReserved && (o.Status == "review" || o.Status == "hold" || (o.Status == "pending" && o.PayBefore > now))
}
func (s *Store) CreateShopOrder(uid int64, id, productID, requestKey string, revision int64, limit int, countActive bool, selectedChannel ...string) (ShopOrder, error) {
	channel := ""
	if len(selectedChannel) > 0 {
		channel = selectedChannel[0]
	}
	return s.CreateShopOrderQuoted(uid, id, productID, requestKey, revision, limit, countActive, channel, nil)
}

func (s *Store) CreateShopOrderQuoted(uid int64, id, productID, requestKey string, revision int64, limit int, countActive bool, channel string, expectedPrice *int64) (ShopOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result ShopOrder
	err := s.mutateAndSaveLocked(func() error {
		u, found := s.state.Users[uid]
		if !found || !u.Active || u.TelegramID <= 0 {
			return ErrNotFound
		}
		if len(id) < 16 || len(requestKey) < 16 || len(requestKey) > 80 {
			return ErrInvalid
		}
		for _, o := range s.state.ShopOrders {
			if o.UID == uid && o.RequestKey == requestKey {
				if o.Product.ID != productID {
					return ErrConflict
				}
				result = o
				return errNoChange
			}
		}
		cfg := s.state.Shop
		if !cfg.Enabled || cfg.Revision != revision {
			return ErrConflict
		}
		var product ShopProduct
		for _, p := range cfg.Products {
			if p.ID == productID && p.Enabled {
				product = p
			}
		}
		if !s.catalogEligibleLocked(u, product, time.Now().Unix()) {
			return ErrInvalid
		}
		if product.ID == "" {
			return ErrNotFound
		}
		if product.ServiceID != "" {
			if !s.serviceShopEligibleLocked(u, product, time.Now().Unix()) {
				return ErrInvalid
			}
		} else {
			if product.Kind == 3 && WhitePurchaseProtected(u) {
				return ErrInvalid
			}
			if product.Kind == 1 && !u.MainMembershipMissing && (u.EmbyID != "" || u.PendingEmby || u.EmbyGrantLocked) {
				return ErrConflict
			}
			if product.Kind == 2 && (u.MainMembershipMissing || u.EmbyID == "" || u.Role == RoleAdmin || u.ExpiredAt < 0) {
				return ErrInvalid
			}
		}
		now := time.Now().Unix()
		product = PriceShopProduct(product, now)
		if expectedPrice != nil && product.PriceCents != *expectedPrice {
			return ErrShopPriceChanged
		}
		reserved, sold, pending := 0, 0, 0
		for _, o := range s.state.ShopOrders {
			active := orderReserves(o, now)
			if o.UID == uid && active {
				pending++
			}
			if stockProductID(o.Product) == productID {
				if active {
					reserved++
				}
				if o.CodeKey != "" && o.Status != "refunded" {
					sold++
				}
			}
		}
		if pending >= 2 || (product.Stock >= 0 && reserved+sold >= product.Stock) {
			return ErrConflict
		}
		if u.EmbyID == "" && !u.PendingEmby && (product.Kind == 1 || product.ServiceID == "" && product.Kind == 3) && limit > 0 && s.embyOccupancyLocked(EmbyOccupancyOptions{CountActiveUsers: countActive, ExcludeUID: uid}) >= limit {
			return ErrEmbyCapacityReached
		}
		if _, exists := s.state.ShopOrders[id]; exists {
			return ErrConflict
		}
		result = ShopOrder{ID: id, UID: uid, Revision: 1, RequestKey: requestKey, Product: product, Channel: cfg.Channel, ReceivingAccount: cfg.ReceivingAccount, Instructions: cfg.Instructions, Status: "pending", CreatedAt: now, UpdatedAt: now, PayBefore: now + 900, CapacityReserved: true}
		if len(cfg.Channels) > 0 {
			target := cfg.DefaultChannel
			if channel != "" {
				target = channel
			}
			found := false
			for _, channel := range cfg.Channels {
				if channel.ID == target && channel.Enabled {
					result.Channel = channel.ID
					result.ReceivingAccount = channel.Account
					result.Instructions = channel.Instructions
					result.PaymentKind = channel.Kind
					result.PaymentQR = channel.QRURL
					found = true
				}
			}
			if !found {
				return ErrInvalid
			}
		}
		s.state.ShopOrders[id] = result
		return nil
	})
	return result, err
}
func (s *Store) SubmitShopPayment(uid int64, id, note string, cancel bool, secretCipher ...string) (ShopOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result ShopOrder
	err := s.mutateAndSaveLocked(func() error {
		o, found := s.state.ShopOrders[id]
		if !found || o.UID != uid {
			return ErrNotFound
		}
		if len(note) > 500 {
			return ErrInvalid
		}
		if !cancel && (o.Status == "review" || o.Status == "hold" || o.Status == "issued") {
			result = o
			return errNoChange
		}
		if o.Status != "pending" {
			return ErrConflict
		}
		if cancel {
			o.Status = "cancelled"
		} else if o.PayBefore <= time.Now().Unix() {
			o.Status = "hold"
			o.CapacityReserved = false
		} else {
			o.Status = "review"
		}
		o.Note = note
		if len(secretCipher) > 0 && secretCipher[0] != "" {
			if len(secretCipher[0]) > 2000 {
				return ErrInvalid
			}
			o.PaymentSecretCipher = secretCipher[0]
		}
		o.Revision++
		o.UpdatedAt = time.Now().Unix()
		s.state.ShopOrders[id] = o
		result = o
		return nil
	})
	return result, err
}

// ConfirmShopPayment commits the verified receipt and the single-use code in
// one state CAS transaction. Repeated confirmations never mint another code.
func (s *Store) ConfirmShopPayment(id string, revision, admin, received, paidAt int64, receiptHash, codeKey, cipher, note string, limit int, countActive bool, receiptKind ...string) (ShopOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result ShopOrder
	err := s.mutateAndSaveLocked(func() error {
		o, ok := s.state.ShopOrders[id]
		if !ok {
			return ErrNotFound
		}
		if o.Status == "issued" {
			if o.ReceiptHash != receiptHash || o.ReceivedCents != received {
				return ErrConflict
			}
			result = o
			return errNoChange
		}
		if o.Revision != revision || (o.Status != "review" && o.Status != "hold" && o.Status != "paid_hold") || received != o.Product.PriceCents || paidAt <= 0 || paidAt > time.Now().Unix()+300 || len(receiptHash) != 64 || len(codeKey) != 64 || cipher == "" || len(note) > 1000 {
			return ErrInvalid
		}
		if o.ReceiptHash != "" && (o.ReceiptHash != receiptHash || o.ReceivedCents != received) {
			return ErrConflict
		}
		for _, other := range s.state.ShopOrders {
			if other.ID != id && other.ReceiptHash == receiptHash {
				return ErrConflict
			}
		}
		if _, exists := s.state.RegCodes[codeKey]; exists {
			return ErrConflict
		}
		u, ok := s.state.Users[o.UID]
		o.ReceiptHash = receiptHash
		o.ReceivedCents = received
		o.PaidAt = paidAt
		if len(receiptKind) > 0 && receiptKind[0] == "manual_order_confirmation" {
			o.ReceiptKind = receiptKind[0]
		}
		o.CheckedBy = admin
		o.AdminNote = note
		ready := ok && u.Active && u.TelegramID > 0 && s.catalogEligibleLocked(u, o.Product, time.Now().Unix())
		if o.Product.ServiceID == "" && o.Product.Kind == 3 && WhitePurchaseProtected(u) {
			ready = false
		}
		if o.Product.ServiceID == "" && o.Product.Kind == 2 && (u.MainMembershipMissing || u.Role == RoleAdmin || u.ExpiredAt < 0) {
			ready = false
		}
		// Recheck stock after a late payment lost its reservation. A paid hold
		// records the real receipt without over-selling or silently dropping it.
		stock := o.Product.Stock
		for _, p := range s.state.Shop.Products {
			if p.ID == o.Product.ID {
				stock = p.Stock
			}
		}
		occupied := 0
		for _, other := range s.state.ShopOrders {
			if other.ID != id && stockProductID(other.Product) == stockProductID(o.Product) && (orderReserves(other, time.Now().Unix()) || (other.CodeKey != "" && other.Status != "refunded")) {
				occupied++
			}
		}
		if stock >= 0 && occupied >= stock {
			ready = false
		}
		if o.Product.ServiceID != "" {
			ready = ready && s.serviceShopEligibleLocked(u, o.Product, time.Now().Unix())
			if u.EmbyID == "" && !u.PendingEmby && limit > 0 && s.embyOccupancyLocked(EmbyOccupancyOptions{CountActiveUsers: countActive, ExcludeShopOrder: id, ExcludeUID: o.UID}) >= limit {
				ready = false
			}
		} else if o.Product.Kind == 1 || (o.Product.Kind == 3 && u.EmbyID == "" && !u.PendingEmby) {
			ready = ready && (u.MainMembershipMissing || u.EmbyID == "" && !u.PendingEmby && !u.EmbyGrantLocked)
			if u.EmbyID == "" && !u.PendingEmby && limit > 0 && s.embyOccupancyLocked(EmbyOccupancyOptions{CountActiveUsers: countActive, ExcludeShopOrder: id, ExcludeUID: o.UID}) >= limit {
				ready = false
			}
		} else {
			ready = ready && u.EmbyID != ""
		}
		if !ready {
			o.Status = "paid_hold"
			o.CapacityReserved = false
			o.Revision++
			o.UpdatedAt = time.Now().Unix()
			s.state.ShopOrders[id] = o
			result = o
			return nil
		}
		now := time.Now().Unix()
		rc := RegCode{Code: codeKey, Type: o.Product.Kind, Days: o.Product.Days, UseCountLimit: 1, Active: true, TargetUID: o.UID, TargetTelegramID: u.TelegramID, Source: "commerce", CreatorUID: admin, CreatedAt: now, CreatedTime: now, ValidityTime: 30 * 24, Note: "shop:" + id}
		rc.ServiceID = o.Product.ServiceID
		rc.WhitelistAction = o.Product.WhitelistAction
		s.state.RegCodes[codeKey] = rc
		o.Status = "issued"
		o.CodeKey = codeKey
		o.EntitlementSourceID = "code:" + codeKey
		o.CodeCipher = cipher
		o.ReceiptHash = receiptHash
		o.ReceivedCents = received
		o.PaidAt = paidAt
		o.CheckedBy = admin
		o.AdminNote = note
		o.Revision++
		o.UpdatedAt = now
		s.state.ShopOrders[id] = o
		result = o
		return nil
	})
	return result, err
}

// Refund submission reserves the code against redemption. Completing a refund
// records a real external transfer reference; this method never sends money.
func (s *Store) ReviewShopOrder(id, action, note, refundReference string, revision, admin int64) (ShopOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result ShopOrder
	err := s.mutateAndSaveLocked(func() error {
		o, found := s.state.ShopOrders[id]
		if !found {
			return ErrNotFound
		}
		if action == "refund_complete" && o.Status == "refunded" && o.RefundReference == refundReference {
			result = o
			return errNoChange
		}
		if strings.TrimSpace(note) == "" && (action == "refund_pending" || action == "refund_complete") {
			return ErrInvalid
		}
		if o.Revision != revision || len(note) > 1000 {
			return ErrConflict
		}
		switch action {
		case "hold":
			if o.Status != "review" && o.Status != "hold" {
				return ErrConflict
			}
			o.Status = "hold"
		case "close_unpaid":
			if (o.Status != "hold" && o.Status != "review" && o.Status != "pending") || strings.TrimSpace(note) == "" {
				return ErrConflict
			}
			o.Status = "closed_unpaid"
		case "refund_pending":
			if o.Status != "issued" && o.Status != "paid_hold" {
				return ErrConflict
			}
			if o.RedeemedAt > 0 {
				if err := s.refundSourceLocked(&o, time.Now().Unix()); err != nil {
					return err
				}
			}
			if o.CodeKey != "" {
				rc, ok := s.state.RegCodes[o.CodeKey]
				if !ok || (rc.UseCount > 0 && o.RedeemedAt == 0) {
					return ErrConflict
				}
				rc.Active = false
				s.state.RegCodes[o.CodeKey] = rc
			}
			o.Status = "refund_pending"
			o.CodeCipher = ""
		case "refund_complete":
			if o.Status != "refund_pending" || strings.TrimSpace(refundReference) == "" || len(refundReference) > 200 {
				return ErrConflict
			}
			for _, other := range s.state.ShopOrders {
				if other.ID != id && other.RefundReference == refundReference {
					return ErrConflict
				}
			}
			o.Status = "refunded"
			o.RefundReference = refundReference
			o.RefundAt = time.Now().Unix()
			if o.PointsCost > 0 {
				si := s.state.Signin[o.UID]
				si.UID = o.UID
				si.Points += o.PointsCost
				if si.Points > 100000000 {
					return ErrInvalid
				}
				s.state.Signin[o.UID] = si
				s.walletEntryLocked(o.UID, admin, "points-refund:"+o.ID, "points_refund", note, o.PointsCost)
			}
		case "extend_code":
			if o.RedeemedAt > 0 || o.Status != "issued" || strings.TrimSpace(note) == "" {
				return ErrConflict
			}
			rc, ok := s.state.RegCodes[o.CodeKey]
			if !ok || !rc.Active || rc.UseCount > 0 || !RegCodeExpired(rc, time.Now().Unix()) {
				return ErrConflict
			}
			rc.ValidityTime = (time.Now().Unix() + 30*86400 - rc.CreatedAt + 3599) / 3600
			s.state.RegCodes[o.CodeKey] = rc
		default:
			return ErrInvalid
		}
		o.AdminNote = note
		o.CheckedBy = admin
		o.Revision++
		o.UpdatedAt = time.Now().Unix()
		s.state.ShopOrders[id] = o
		result = o
		return nil
	})
	return result, err
}

func (s *Store) RevokeShopSession(ctx context.Context, token, botKey string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM twilight_mini_sessions WHERE token_hash=$1 AND bot_hash=$2`, identityDigest(token), identityDigest("shop-session|"+botKey))
	return err
}

// Reuse the ephemeral session table with domain-separated purpose keys. Import
// and restore already clear this table, invalidating login codes and sessions.
func (s *Store) CreateShopLoginCode(ctx context.Context, u User, code, botKey string, now int64) error {
	if !u.Active || u.TelegramID <= 0 || len(code) != 20 {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `DELETE FROM twilight_mini_sessions WHERE uid=$1 AND bot_hash=$2`, u.UID, identityDigest("shop-code|"+botKey))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO twilight_mini_sessions(token_hash,uid,proof_hash,nonce_hash,bot_hash,expires_at,created_at,telegram_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, identityDigest(code), u.UID, identityDigest("shop-code|"+code), identityDigest(code), identityDigest("shop-code|"+botKey), now+300, now, u.TelegramID)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) ConsumeShopLoginCode(ctx context.Context, code, botKey string, now int64) (User, error) {
	var uid, tgid int64
	err := s.db.QueryRowContext(ctx, `DELETE FROM twilight_mini_sessions WHERE token_hash=$1 AND bot_hash=$2 AND expires_at>$3 RETURNING uid,telegram_id`, identityDigest(strings.ToUpper(strings.TrimSpace(code))), identityDigest("shop-code|"+botKey), now).Scan(&uid, &tgid)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u, ok := s.User(uid)
	if !ok || !u.Active || tgid <= 0 || tgid != u.TelegramID {
		return User{}, ErrNotFound
	}
	return u, nil
}
