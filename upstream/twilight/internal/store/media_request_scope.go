package store

// An unbound season or episode range covers the full series / season.
func MediaRequestScopeOverlaps(a, b MediaRequest) bool {
	if a.Season > 0 && b.Season > 0 && a.Season != b.Season {
		return false
	}
	low := func(r MediaRequest) int {
		if r.EpisodeStart > 0 {
			return r.EpisodeStart
		}
		return 1
	}
	high := func(r MediaRequest) int {
		if r.EpisodeEnd > 0 {
			return r.EpisodeEnd
		}
		if r.EpisodeStart > 0 {
			return r.EpisodeStart
		}
		return 10000
	}
	return low(a) <= high(b) && low(b) <= high(a)
}
