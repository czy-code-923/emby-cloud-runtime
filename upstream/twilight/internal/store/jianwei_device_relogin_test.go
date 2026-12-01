package store

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestJianweiDeviceReadmissionAtomicQuotaAndIsolation(t *testing.T) {
	s, u, _ := retentionFixture(t)
	_, err := s.UpdateUser(u.UID, func(v *User) error { v.EmbyID = "quota-viewer"; v.Active = true; return nil })
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateUser(User{Username: "other-device-owner", Active: true, EmbyID: "other-viewer"})
	if err != nil {
		t.Fatal(err)
	}
	otherHash := strings.Repeat("f", 64)
	if err = s.AdmitMediaClientLogin(other.UID, otherHash, "other-viewer", MediaDevice{ID: "device-0"}, func(User) int { return 1 }); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if s.AdmitMediaClientLogin(u.UID, fmt.Sprintf("%064x", i+1), "quota-viewer", MediaDevice{ID: fmt.Sprintf("device-%d", i)}, func(User) int { return 2 }) == nil {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 2 {
		t.Fatal("concurrent login quota", accepted.Load())
	}
	current, _ := s.User(u.UID)
	device := current.MediaDevices[0]
	if err = s.RemoveMediaDevice(u.UID, device.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.AdmitMediaClientLogin(u.UID, strings.Repeat("e", 64), "quota-viewer", device, func(User) int { return 2 }); err != nil {
		t.Fatal("password re-admission", err)
	}
	if _, found := s.MediaClientLogin(otherHash); !found {
		t.Fatal("another account session revoked")
	}
	current, _ = s.User(u.UID)
	if len(current.MediaDevices) != 2 {
		t.Fatal("relogin quota wrong", current.MediaDevices)
	}
}

func TestJianweiDeviceReadmissionSurvivesLegacyNormalization(t *testing.T) {
	s, u, _ := retentionFixture(t)
	u, err := s.UpdateUser(u.UID, func(v *User) error { v.EmbyID = "legacy-viewer"; v.Active = true; return nil })
	if err != nil {
		t.Fatal(err)
	}
	limit := func(User) int { return 1 }
	if err = s.ClaimMediaDevice(u.UID, "8", "old native ID", limit); err != nil {
		t.Fatal(err)
	}
	if err = s.RemoveMediaDevice(u.UID, "8"); err != nil {
		t.Fatal(err)
	}
	mapping := map[string]string{"8": "reported-phone"}
	if err = s.NormalizeMediaDeviceIDs(u.UID, mapping); err != nil {
		t.Fatal(err)
	}
	if err = s.AdmitMediaClientLogin(u.UID, strings.Repeat("d", 64), u.EmbyID, MediaDevice{ID: "reported-phone"}, limit); err != nil {
		t.Fatal(err)
	}
	if err = s.NormalizeMediaDeviceIDs(u.UID, mapping); err != nil {
		t.Fatal(err)
	}
	after, _ := s.User(u.UID)
	if len(after.MediaDevices) != 1 || after.MediaDevices[0].ID != "reported-phone" || len(after.MediaRevokedDevices) != 0 {
		t.Fatal("stale alias revoked a password-authenticated login", after.MediaDevices, after.MediaRevokedDevices)
	}
}
