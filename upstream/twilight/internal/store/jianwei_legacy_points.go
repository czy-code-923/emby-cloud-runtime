package store

import (
	"github.com/prejudice-studio/twilight/internal/retention"
	"strings"
)

// These are the original ordinary-renewal SKUs. Editing their listing does not
// change A-mode retention costs or rewrite already-issued orders and codes.
type LegacyPointsPlan struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Days    int    `json:"days"`
	Points  int    `json:"points"`
	Enabled bool   `json:"enabled"`
}

func sameLegacyPointsPlans(a, b []LegacyPointsPlan) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func validLegacyPointsPlans(plans []LegacyPointsPlan) bool {
	if len(plans) != 3 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range plans {
		if (p.ID != "month" && p.ID != "quarter" && p.ID != "year") || seen[p.ID] || strings.TrimSpace(p.Name) == "" || len(p.Name) > 120 || p.Days < 1 || p.Days > 3650 || p.Points < 1 || p.Points > 10000000 {
			return false
		}
		seen[p.ID] = true
	}
	return true
}

func (s *Store) legacyPointsPlansLocked() []LegacyPointsPlan {
	if s.state.Shop.CatalogUnified {
		plans := []LegacyPointsPlan{}
		for _, id := range []string{"month", "quarter", "year"} {
			plan := LegacyPointsPlan{ID: id, Name: id, Days: 30, Points: 1}
			for _, p := range s.state.Shop.Products {
				if p.ID == s.state.Shop.LegacyAliases[id] && p.ServiceID == "" && p.Kind == 2 {
					plan.Name = p.Name
					plan.Days = p.Days
					plan.Points = max(1, p.PointsPrice)
					plan.Enabled = p.PointsEnabled
				}
			}
			plans = append(plans, plan)
		}
		return plans
	}
	if len(s.state.Shop.LegacyPointsPlans) > 0 {
		return cloneSlice(s.state.Shop.LegacyPointsPlans)
	}
	p := s.state.Retention.Policy
	if p.Revision == 0 {
		p = retention.DefaultPolicy()
	}
	return []LegacyPointsPlan{{"month", "影视月卡", 30, p.MonthPoints, p.Enabled}, {"quarter", "影视季卡", 90, p.QuarterPoints, p.Enabled}, {"year", "影视年卡", 365, p.YearPoints, p.Enabled}}
}

func (s *Store) legacyPointsPlanLocked(id string) (LegacyPointsPlan, bool) {
	for _, p := range s.legacyPointsPlansLocked() {
		if p.ID == id {
			return p, true
		}
	}
	return LegacyPointsPlan{}, false
}
