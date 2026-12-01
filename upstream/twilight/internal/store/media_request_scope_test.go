package store

import "testing"

func TestMediaRequestEpisodeScopeOverlap(t *testing.T) {
	cases := []struct {
		a, b MediaRequest
		want bool
	}{
		{MediaRequest{}, MediaRequest{Season: 2, EpisodeStart: 5}, true},
		{MediaRequest{Season: 1, EpisodeStart: 1, EpisodeEnd: 3}, MediaRequest{Season: 1, EpisodeStart: 4, EpisodeEnd: 8}, false},
		{MediaRequest{Season: 1, EpisodeStart: 3}, MediaRequest{Season: 1, EpisodeStart: 3}, true},
		{MediaRequest{Season: 1}, MediaRequest{Season: 2}, false},
	}
	for _, c := range cases {
		if MediaRequestScopeOverlaps(c.a, c.b) != c.want {
			t.Fatalf("wrong overlap: %+v %+v", c.a, c.b)
		}
	}
}
