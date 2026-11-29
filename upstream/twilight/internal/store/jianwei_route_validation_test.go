package store

import "testing"

func TestJianweiPermanentProductAndPlaybackRuleValidation(t *testing.T) {
	for _, p := range []ShopProduct{{Kind: 1, Days: -1}, {Kind: 2, Days: -1}, {Kind: 3, ServiceID: "music", Days: -1}, {Kind: 3, Days: 0}, {Kind: 3, Days: 3651}} {
		if ValidShopProductDays(p) {
			t.Fatal("invalid permanence accepted", p)
		}
	}
	if !ValidShopProductDays(ShopProduct{Kind: 3, Days: -1}) || !ValidShopProductDays(ShopProduct{Kind: 3, Days: 3650}) {
		t.Fatal("permanent/legacy duration rejected")
	}
	s, u, _ := shopFixture(t, 1)
	_ = u
	rules := []PlaybackRoute{{Host: "a.example.test", Restricted: true, LibraryIDs: []string{"movies", "tv"}}, {Host: "b.example.test", Restricted: true, LibraryIDs: []string{"movies", "tv"}}}
	if e := s.SavePlaybackRoutes(rules, 0); e != nil {
		t.Fatal(e)
	}
	rules[0].LibraryIDs[0] = "mutated"
	view := s.PlaybackRoutes()
	if view.Items[0].LibraryIDs[0] != "movies" {
		t.Fatal("caller mutated persisted ACL")
	}
	view.Items[0].LibraryIDs[0] = "also-mutated"
	if s.PlaybackRoutes().Items[0].LibraryIDs[0] != "movies" {
		t.Fatal("reader mutated persisted ACL")
	}
	if e := s.SavePlaybackRoutes(rules, 0); e != ErrConflict {
		t.Fatal("stale route save", e)
	}
	for _, host := range []string{"https://evil.test", "evil.test/path", "user@evil.test", "evil.test?x=1", "UPPER.test"} {
		if ValidatePlaybackRoutes(PlaybackRouteState{Items: []PlaybackRoute{{Host: host}}}) == nil {
			t.Fatal("invalid host accepted", host)
		}
	}
}
