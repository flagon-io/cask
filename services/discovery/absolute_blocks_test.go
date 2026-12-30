package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestChooseAbsoluteSequence(t *testing.T) {
	const first = "111111111111111111111111"
	const second = "222222222222222222222222"
	const selected = testGroupKey + ":" + second
	var mode atomic.Value
	mode.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42":
			send(map[string]any{"id": 42, "name": "Show", "episode_groups": testGroupList(), "seasons": []map[string]int{{"season_number": 2, "episode_count": 2}}})
		case "/tv/42/episode_groups":
			send(testGroupList())
		case "/tv/episode_group/" + testGroupKey:
			a, b := testGroupDetails(), testGroupDetails()
			b[0]["order"], b[1]["order"] = 1, 2
			left := map[string]any{"order": 0, "id": first, "name": "Broadcast", "episodes": a}
			right := map[string]any{"order": 1, "id": second, "name": "Home video", "episodes": b}
			count := 6
			switch mode.Load() {
			case "move":
				left["order"], right["order"], right["name"] = 1, 0, "Renamed"
			case "removed":
				right["id"] = "333333333333333333333333"
			case "duplicate":
				right["id"] = first
			case "foreign":
				a[0]["show_id"] = 43
			case "ambiguous":
				left["order"] = 1
			case "conflict":
				a[0]["id"] = 999
			case "changed":
				right["episodes"] = a
			case "missing":
				count++
			}
			send(map[string]any{"id": testGroupKey, "type": 2, "group_count": 2, "episode_count": count, "groups": []any{right, left}})
		default:
			t.Error("unexpected provider path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	preview, err := s.seriesSearchOptions(ctx, 42, "")
	if err != nil || preview.AbsoluteOrder != nil || len(preview.AbsoluteBlocks) != 2 || preview.AbsoluteBlocks[1].GroupID != selected {
		t.Fatal("implicit selection", preview, err)
	}
	if _, err := s.absoluteOrder(ctx, 42, testGroupKey); err == nil {
		t.Fatal("used a parent without reviewing a sequence")
	}
	preview, err = s.seriesSearchOptions(ctx, 42, selected)
	if err != nil || preview.AbsoluteOrder == nil || preview.AbsoluteOrder.GroupID != selected || len(preview.AbsoluteOrder.Irregular) != 1 || !slices.Equal(preview.AbsoluteOrder.Irregular[0].Positions, []int{3, 2}) {
		t.Fatal("preview", preview, err)
	}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1, ProviderID: 101}, {Number: 2, ProviderID: 102}}}
	m := contract.Media{Kind: "series", TMDBID: 42, AbsoluteGroup: selected, SeasonNumber: 2, EpisodeNumber: 1, AbsoluteEpisodeID: 101, AbsolutePosition: 3, AbsoluteStart: 3}
	for _, v := range []string{"", "move", "removed", "duplicate", "foreign", "ambiguous", "conflict", "changed", "missing"} {
		mode.Store(v)
		got, err := s.verifiedPositions(ctx, m, season)
		if v == "" || v == "move" {
			if err != nil || !slices.Equal(got, []int{3, 2}) {
				t.Fatal(v, got, err)
			}
		} else if err == nil {
			t.Fatal("accepted stale or mixed numbering", v, got)
		}
	}
	for _, id := range []string{testGroupKey + ":", testGroupKey + ":../other", selected + ":" + first, "000000000000000000000000:" + second} {
		if _, err := s.seriesSearchOptions(ctx, 42, id); err == nil {
			t.Fatal("accepted order", id)
		}
	}
}
