package store

import (
	"errors"
	"testing"
	"time"
)

func TestJianweiSchedulerAutomaticCleanupProtectsPointsOrdersAndIdentities(t *testing.T) {
	for _, kind := range []string{"empty", "points", "service-history", "order", "pending", "rebind", "recent"} {
		t.Run(kind, func(t *testing.T) {
			s, _, _ := shopFixture(t, -1)
			old := time.Now().Add(-30 * 24 * time.Hour).Unix()
			u, err := s.CreateUser(User{Username: "idle-" + kind, Role: RoleNormal, Active: true})
			if err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			v := s.state.Users[u.UID]
			v.CreatedAt, v.RegisterTime = old, old
			s.state.Users[u.UID] = v
			if err = s.saveLocked(); err != nil {
				t.Fatal(err)
			}
			s.mu.Unlock()
			cutoff := time.Now().Add(-7 * 24 * time.Hour).Unix()
			if !s.AutomaticUserCleanupEligible(u.UID, cutoff, false) {
				t.Fatal("empty idle profile not eligible")
			}
			// Award or purchase after the scan, before the atomic deletion.
			s.mu.Lock()
			v = s.state.Users[u.UID]
			switch kind {
			case "points":
				s.state.Signin[u.UID] = Signin{UID: u.UID, Points: 20}
			case "service-history":
				if s.state.Services.Grants == nil {
					s.state.Services.Grants = map[int64]map[string]int64{}
				}
				s.state.Services.Grants[u.UID] = map[string]int64{"music": old}
			case "order":
				s.state.ShopOrders["awaiting-review"] = ShopOrder{ID: "awaiting-review", UID: u.UID, Status: "review"}
			case "pending":
				v.PendingEmby = true
			case "rebind":
				v.RebindingInProgress = true
			case "recent":
				v.EmbyUnboundAt = time.Now().Unix()
			}
			s.state.Users[u.UID] = v
			if err = s.saveLocked(); err != nil {
				t.Fatal(err)
			}
			s.mu.Unlock()
			err = s.DeleteUserAutomatically(u.UID, cutoff, false)
			_, exists := s.User(u.UID)
			if kind == "empty" {
				if err != nil || exists {
					t.Fatal("empty profile not removed", err)
				}
			} else if !errors.Is(err, ErrConflict) || !exists {
				t.Fatal("valuable state removed", kind, err)
			}
		})
	}
}
