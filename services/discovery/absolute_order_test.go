package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const testGroupKey = "abcdef0123456789abcdef01"

func testGroupList() map[string]any {
	return map[string]any{"id": 42, "results": []map[string]any{{"type": 2, "id": testGroupKey}}}
}
func testGroupDetails() []map[string]int {
	return []map[string]int{
		{"id": 102, "show_id": 42, "season_number": 2, "episode_number": 2, "order": 2},
		{"id": 101, "show_id": 42, "season_number": 2, "episode_number": 1, "order": 1},
		{"id": 100, "show_id": 42, "season_number": 0, "episode_number": 1, "order": 0},
	}
}
func groupResponse(episodes []map[string]int) map[string]any {
	return map[string]any{"id": testGroupKey, "type": 2, "group_count": 1, "episode_count": 3, "groups": []map[string]any{{"episodes": episodes}}}
}
func TestAbsoluteOrderVerification(t *testing.T) {
	for _, tc := range []string{"good", "duplicate order", "duplicate ID", "gap", "missing order", "split", "wrong series", "wrong episode", "wrong group", "bad count", "ambiguous", "duplicate group", "removed group", "inverted", "outage"} {
		t.Run(tc, func(t *testing.T) {
			list, eps := testGroupList(), testGroupDetails()
			raw := groupResponse(eps)
			switch tc {
			case "duplicate order":
				eps[0]["order"] = 1
			case "duplicate ID":
				eps[0]["id"] = 101
			case "gap":
				eps[0]["order"] = 3
			case "missing order":
				delete(eps[2], "order")
			case "split":
				raw["group_count"] = 2
			case "wrong series":
				eps[0]["show_id"] = 43
			case "wrong episode":
				eps[0]["id"] = 900
			case "wrong group":
				raw["id"] = "other"
			case "bad count":
				raw["episode_count"] = 2
			case "duplicate group":
				list["results"] = []map[string]any{{"type": 2, "id": testGroupKey}, {"type": 2, "id": testGroupKey}}
			case "removed group":
				list["results"] = []map[string]any{{"type": 1, "id": testGroupKey}}
			case "ambiguous":
				list["results"] = []map[string]any{{"type": 2, "id": testGroupKey}, {"type": 2, "id": "0123456789abcdef01234567"}}
			case "inverted":
				eps[0]["order"], eps[1]["order"] = 1, 2
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("unsafe request")
				}
				send := json.NewEncoder(w).Encode
				switch r.URL.Path {
				case "/tv/42":
					send(map[string]any{"id": 42, "name": "Show", "episode_groups": list, "seasons": []map[string]int{{"season_number": 2, "episode_count": 2}}})
				case "/tv/42/episode_groups":
					send(list)
				case "/tv/episode_group/" + testGroupKey:
					if tc == "outage" {
						w.WriteHeader(503)
						return
					}
					send(raw)
				default:
					t.Error(r.URL.Path)
				}
			}))
			defer srv.Close()
			s, err := Open("", srv.URL)
			if err != nil || s.SetEnvironmentToken("fixture") != nil {
				t.Fatal("setup")
			}
			options, err := s.seriesSearchOptions(t.Context(), 42, "")
			if err != nil {
				t.Fatal(err)
			}
			if tc == "good" || tc == "wrong episode" {
				if options.AbsoluteOrder == nil || len(options.AbsoluteOrder.Seasons) != 1 || options.AbsoluteOrder.Seasons[0].First != 2 {
					t.Fatal(options)
				}
			} else if tc == "inverted" {
				if options.AbsoluteOrder == nil || len(options.AbsoluteOrder.Irregular) != 1 || len(options.AbsoluteOrder.Seasons) != 0 || options.AbsoluteOrder.Irregular[0].Positions[0] != 3 {
					t.Fatal(options)
				}
			} else if options.AbsoluteOrder != nil {
				t.Fatal("ambiguous recommendation")
			}
			if tc == "ambiguous" {
				if len(options.AbsoluteGroups) != 2 {
					t.Fatal(options)
				}
				selected, err := s.seriesSearchOptions(t.Context(), 42, testGroupKey)
				if err != nil || selected.AbsoluteOrder == nil || selected.AbsoluteOrder.GroupID != testGroupKey {
					t.Fatal(selected, err)
				}
				for _, key := range []string{"../other", "000000000000000000000000"} {
					if _, err := s.seriesSearchOptions(t.Context(), 42, key); err == nil {
						t.Fatal("accepted unlisted group")
					}
				}
			}
			m := contract.Media{TMDBID: 42, AbsoluteGroup: testGroupKey, AbsoluteStart: 2}
			season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1, ProviderID: 101}, {Number: 2, ProviderID: 102}}}
			if err := s.verifyAbsoluteOrder(t.Context(), m, season); (err == nil) != (tc == "good" || tc == "ambiguous") {
				t.Fatal(err)
			}
			m.AbsoluteStart = 1
			if s.verifyAbsoluteOrder(t.Context(), m, season) == nil {
				t.Fatal("wrong offset")
			}
		})
	}
}

func TestAbsoluteGroupSubscription(t *testing.T) {
	var conflict atomic.Bool
	conflict.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42/episode_groups":
			send(testGroupList())
		case "/tv/episode_group/" + testGroupKey:
			eps := testGroupDetails()
			if conflict.Load() {
				eps[0]["id"] = 103
			}
			send(groupResponse(eps))
		case "/tv/42/season/2":
			w.Write([]byte(`{"season_number":2,"episodes":[{"id":101,"season_number":2,"episode_number":1,"air_date":"2023-01-01"},{"id":102,"season_number":2,"episode_number":2,"air_date":"2099-01-02"}]}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.SetEnvironmentToken("fixture") != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "Show", Year: "2023", SeasonNumber: 2, EpisodeNumber: 1, AbsoluteGroup: testGroupKey, AbsoluteEpisodeID: 101, AbsoluteStart: 2}
	in := contract.MonitorInput{Kind: "series", TMDBID: 42, Season: 2, Episodes: []int{1}, FollowSeason: true, AbsoluteGroup: testGroupKey, AbsoluteStart: 2, Rule: *testMovieRule()}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	if err := s.commit(s.state); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []bool{true, false} {
		conflict.Store(bad)
		s = open()
		if err := s.refreshSeason(t.Context(), s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
		s = open()
		f := s.state.Following[0]
		if bad {
			if f.Problem == "" || len(s.state.Monitors) != 0 || len(f.Known) != 1 {
				t.Fatal("accepted stale episode")
			}
		} else if f.Problem != "" || len(s.state.Monitors) != 1 || s.state.Monitors[0].Media.AbsoluteEpisodeID != 102 || s.state.Monitors[0].Media.AbsoluteGroup != testGroupKey {
			t.Fatal("missing verified follow", f)
		}
	}
}

func TestAbsolutePackPeerChanged(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	m := contract.Media{Kind: "series", Title: "Show", TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 1, Year: "2023", AbsoluteGroup: testGroupKey, AbsoluteStart: 2, AbsoluteEpisodeID: 101, AbsolutePackEnd: 3}
	peer := m
	peer.EpisodeNumber, peer.AbsoluteEpisodeID = 2, 102
	if _, err := appendTargets(&s.state, []monitorRecord{{Media: m}, {Media: peer}}, monitorPolicy{Rule: *testMovieRule()}, true); err != nil {
		t.Fatal(err)
	}
	key, _ := ident.NewV7()
	for id, j := range s.state.Jobs {
		j.PackGroup = key
		s.state.Jobs[id] = j
	}
	id := s.state.Monitors[0].ID
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1, ProviderID: 101, AirDate: "2023-01-01"}, {Number: 2, ProviderID: 103, AirDate: "2023-01-02"}}}
	if held, err := s.checkPackSchedule(contract.Request{ID: id, Media: m}, s.state.Jobs[id], season, time.Now()); err != nil || !held || s.state.Jobs[id].Display.Status != "blocked" {
		t.Fatal(held, err)
	}
}

func TestIrregularOrderSubscription(t *testing.T) {
	t.Run("reset", func(t *testing.T) { testIrregularSubscription(t, 0) })
	t.Run("continuing", func(t *testing.T) { testIrregularSubscription(t, 1088) })
}
func testIrregularSubscription(t *testing.T, offset int) {
	var moved atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42/episode_groups":
			send(testGroupList())
		case "/tv/episode_group/" + testGroupKey:
			eps := testGroupDetails()
			// The special follows episode two, episode one airs last.
			eps[0]["order"], eps[1]["order"], eps[2]["order"] = 0, 2, 1
			eps = append(eps, map[string]int{"id": 103, "show_id": 42, "season_number": 2, "episode_number": 3, "order": 3})
			if moved.Load() {
				eps[0]["order"], eps[2]["order"] = 1, 0
			}
			for _, ep := range eps {
				if ep["season_number"] == 2 {
					ep["episode_number"] += offset
				}
			}
			raw := groupResponse(eps)
			raw["episode_count"] = 4
			send(raw)
		case "/tv/42/season/2":
			rows := []map[string]int{}
			for i := 1; i <= 3; i++ {
				rows = append(rows, map[string]int{"id": 100 + i, "season_number": 2, "episode_number": offset + i})
			}
			send(map[string]any{"season_number": 2, "episodes": rows})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, srv.URL)
		if err != nil || s.SetEnvironmentToken("fixture") != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "Show", Year: "2023", SeasonNumber: 2, AbsoluteGroup: testGroupKey, AbsoluteStart: 3}
	season, err := s.season(ctx, 42, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range [][]int{nil, {3, 1}, {3, 2, 4}, {3, 1, 4, 5}} {
		if _, err := s.verifySeasonOrder(ctx, m, season, wrong, false); err == nil {
			t.Fatal("unreviewed map", wrong)
		}
	}
	if _, err := s.verifySeasonOrder(ctx, m, season, []int{3, 1, 4}, false); err != nil {
		t.Fatal(err)
	}
	m.EpisodeNumber, m.AbsoluteEpisodeID, m.AbsolutePosition = offset+2, 102, 1
	if !validAbsolute(m) || s.verifyAbsoluteOrder(ctx, m, season) != nil || feedPrefixes(m, false)[0] != "absolute:show:1:" || searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule()).Absolute != 1 {
		t.Fatal(m)
	}
	in := contract.MonitorInput{Kind: "series", TMDBID: 42, Season: 2, Episodes: []int{offset + 2, offset + 1}, FollowSeason: true, AbsoluteGroup: testGroupKey, AbsoluteStart: 3, AbsolutePositions: []int{3, 1}, Rule: *testMovieRule()}
	if err := followSeason(&s.state, m, in); err != nil {
		t.Fatal(err)
	}
	if err := s.commit(s.state); err != nil {
		t.Fatal(err)
	}
	moved.Store(true)
	if s.verifyAbsoluteOrder(ctx, m, season) == nil {
		t.Fatal("changed part accepted")
	}
	for _, bad := range []bool{true, false} {
		moved.Store(bad)
		s = open()
		if err := s.refreshSeason(ctx, s.state.Following[0].Next); err != nil {
			t.Fatal(err)
		}
		s = open()
		f := s.state.Following[0]
		if bad {
			if f.Problem == "" || len(s.state.Monitors) != 0 || !slices.Equal(f.AbsolutePositions, []int{3, 1}) {
				t.Fatal("accepted moved release")
			}
		} else if f.Problem != "" || len(s.state.Monitors) != 1 || s.state.Monitors[0].Media.EpisodeNumber != offset+3 || s.state.Monitors[0].Media.AbsolutePosition != 4 || !slices.Equal(f.AbsolutePositions, []int{3, 1, 4}) {
			t.Fatal("lost new episode after restart", f)
		}
	}
}

func TestMappedBatchAcrossSpecial(t *testing.T) {
	m := contract.Media{Kind: "series", AbsoluteGroup: testGroupKey, SeasonNumber: 2, EpisodeNumber: 2, AbsoluteEpisodeID: 102, AbsolutePosition: 15, AbsoluteStart: 13, AbsolutePackEnd: 16}
	m.BatchEpisodes = batchEpisodes(m, []int{13, 15, 16})
	if !slices.Equal(m.BatchEpisodes, []int{1, 0, 2, 3}) || !validAbsolute(m) {
		t.Fatal(m)
	}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if !q.MappedBatch || q.AbsolutePackStart != 13 || q.Absolute != 15 || q.AbsoluteEnd != 16 {
		t.Fatal(q)
	}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1}, {Number: 2}, {Number: 3}}}
	if !matchesAbsoluteSeason(m, season) {
		t.Fatal("missing season")
	}
	a := absoluteMapping{bySeason: map[int]map[int]absoluteEpisode{0: {}, 2: {}}}
	for i, n := range m.BatchEpisodes {
		order := i + 12
		ep := absoluteEpisode{Number: n, Order: &order, Runtime: 24}
		if n == 0 {
			ep.Number = 1
			a.bySeason[0][1] = ep
		} else {
			a.bySeason[2][n] = ep
		}
	}
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, date := range []string{"", "bad", "2026-01-03", "2026-01-01"} {
		special := a.bySeason[0][1]
		special.AirDate = date
		a.bySeason[0][1] = special
		if a.airedSpecials(m, now) != (date == "2026-01-01") {
			t.Fatal(date)
		}
	}
	if a.batchRuntime(m) != 96 {
		t.Fatal("missing special runtime")
	}
	delete(a.bySeason[0], 1)
	if a.airedSpecials(m, now) || a.batchRuntime(m) != 0 {
		t.Fatal("unconfirmed special")
	}
	for _, positions := range [][]int{{15, 13, 16}, {13, 13, 16}, {13, 14, 15}, {13, 15, 16, 17}} {
		if batchEpisodes(m, positions) != nil {
			t.Fatal(positions)
		}
	}
	m.AbsolutePackStart = 15
	m.BatchEpisodes = batchEpisodes(m, []int{13, 15, 16, 18})
	if !slices.Equal(m.BatchEpisodes, []int{2, 3}) || !validAbsolute(m) || packIncludes(m, 1) || !matchesAbsoluteSeason(m, season) {
		t.Fatal(m)
	}
	m.AbsolutePosition = 14
	if validAbsolute(m) {
		t.Fatal("wrong position")
	}
}

func TestMappedBatchRechecksUnselectedPositions(t *testing.T) {
	var changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42/episode_groups":
			send(testGroupList())
		case "/tv/episode_group/" + testGroupKey:
			eps := testGroupDetails()
			eps[1]["order"] = 0
			eps[2]["order"] = 1
			if changed.Load() {
				eps[0]["order"] = 1
				eps[2]["order"] = 2
			}
			raw := groupResponse(eps)
			raw["groups"] = []map[string]any{{"episodes": []any{eps[0], eps[1], map[string]any{"id": 100, "show_id": 42, "season_number": 0, "episode_number": 1, "air_date": "2020-01-01", "order": eps[2]["order"]}}}}
			send(raw)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil {
		t.Fatal("setup")
	}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1, ProviderID: 101}, {Number: 2, ProviderID: 102}}}
	m := contract.Media{TMDBID: 42, SeasonNumber: 2, EpisodeNumber: 1, AbsoluteGroup: testGroupKey, AbsoluteStart: 1, AbsolutePosition: 1, AbsoluteEpisodeID: 101, AbsolutePackEnd: 3, BatchEpisodes: []int{1, 0, 2}}
	if err := s.verifyAbsoluteOrder(t.Context(), m, season); err != nil {
		t.Fatal(err)
	}
	changed.Store(true)
	if err := s.verifyAbsoluteOrder(t.Context(), m, season); err == nil {
		t.Fatal("accepted a moved special despite an unchanged selected episode")
	}
}

func TestReorderedBatch(t *testing.T) {
	positions := []int{15, 13, 16, 12}
	m := contract.Media{Kind: "series", SeasonNumber: 2, EpisodeNumber: 4, AbsoluteGroup: testGroupKey, AbsoluteEpisodeID: 104, AbsolutePosition: 12, AbsoluteStart: 15, AbsolutePackEnd: 16}
	m.BatchEpisodes = batchEpisodes(m, positions)
	if !slices.Equal(m.BatchEpisodes, []int{4, 2, 0, 1, 3}) || !validAbsolute(m) || packFirst(m) != 12 {
		t.Fatal(m)
	}
	q := searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule())
	if q.Absolute != 12 || q.AbsolutePackStart != 12 || q.AbsoluteEnd != 16 || !q.MappedBatch {
		t.Fatal(q)
	}
	for _, bad := range [][]int{{4, 2, 1, 0, 3}, {4, 2, 2, 1, 3}, {4, 2, 0, 1, 5}, {0, 2, 4, 1, 3}} {
		m.BatchEpisodes = bad
		if validAbsolute(m) {
			t.Fatal(bad)
		}
	}
	m.AbsolutePackStart, m.AbsolutePackEnd = 12, 13
	m.BatchEpisodes = batchEpisodes(m, positions)
	if !slices.Equal(m.BatchEpisodes, []int{4, 2}) || !validAbsolute(m) || packIncludes(m, 1) || packIncludes(m, 3) {
		t.Fatal(m)
	}
	m.AbsolutePackEnd = 14
	if batchEpisodes(m, positions) != nil {
		t.Fatal("special at boundary")
	}
}

func TestContinuingReorderedBatch(t *testing.T) {
	positions := []int{15, 13, 16}
	m := contract.Media{Kind: "series", SeasonNumber: 2, EpisodeNumber: 1090, AbsoluteGroup: testGroupKey, AbsoluteEpisodeID: 9013, AbsolutePosition: 13, AbsoluteStart: 15, AbsolutePackEnd: 16, BatchFirstEpisode: 1089}
	season := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 1089}, {Number: 1090}, {Number: 1091}}}
	m.BatchEpisodes = batchEpisodes(m, positions)
	if !slices.Equal(m.BatchEpisodes, []int{1090, 0, 1089, 1091}) || !validAbsolute(m) || !matchesAbsoluteSeason(m, season) {
		t.Fatal(m)
	}
	for _, bad := range []int{0, 1, 1088, 1090, 9999} {
		wrong := m
		wrong.BatchFirstEpisode = bad
		if validAbsolute(wrong) || sameBatch(m, wrong) {
			t.Fatal("accepted changed origin", bad)
		}
	}
	m.AbsolutePackStart = 15
	m.BatchEpisodes = batchEpisodes(m, positions)
	m.EpisodeNumber, m.AbsoluteEpisodeID, m.AbsolutePosition = 1091, 9014, 16
	if !slices.Equal(m.BatchEpisodes, []int{1089, 1091}) || !validAbsolute(m) || packIncludes(m, 1090) || !matchesAbsoluteSeason(m, season) {
		t.Fatal("partial batch", m)
	}
	clearPackScope(&m)
	if !validAbsolute(m) || absoluteNumber(m) != 16 || m.BatchFirstEpisode != 0 || m.AbsoluteEpisodeID != 9014 {
		t.Fatal("lost individual mapping")
	}
}

func TestSeparateSpecialsBlock(t *testing.T) {
	for _, mode := range []string{"valid", "foreign", "duplicate", "mixed", "second regular", "ambiguous", "bad order"} {
		t.Run(mode, func(t *testing.T) {
			special := map[string]int{"show_id": 42, "season_number": 0, "episode_number": 1, "order": 0, "id": 11}
			regular := []map[string]int{}
			for i := 1; i <= 4; i++ {
				n := 1
				if i >= 3 {
					n = 2
				}
				regular = append(regular, map[string]int{"show_id": 42, "season_number": n, "episode_number": i, "order": i - 1, "id": 100 + i})
			}
			index := 0
			switch mode {
			case "foreign":
				special["show_id"] = 41
			case "duplicate":
				special["id"] = 101
			case "mixed":
				regular[0]["season_number"] = 0
			case "second regular":
				special["season_number"] = 1
			case "ambiguous":
				index = 1
			case "bad order":
				regular[3]["order"] = 4
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := json.NewEncoder(w).Encode
				if r.URL.Path == "/tv/42/episode_groups" {
					send(testGroupList())
					return
				}
				send(map[string]any{"id": testGroupKey, "type": 2, "episode_count": 5, "group_count": 2, "groups": []map[string]any{{"order": 1, "episodes": regular}, {"order": index, "episodes": []map[string]int{special}}}})
			}))
			defer srv.Close()
			s, err := Open("", srv.URL)
			if err != nil || s.SetEnvironmentToken("fixture") != nil {
				t.Fatal(err)
			}
			order, err := s.absoluteOrder(t.Context(), 42, testGroupKey)
			if mode != "valid" {
				if err == nil {
					t.Fatal("ambiguous numbering accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			suggestion := order.suggestion(map[int]int{2: 2})
			if suggestion == nil || len(suggestion.Seasons) != 1 || suggestion.Seasons[0].FirstEpisode != 3 || suggestion.Seasons[0].First != 3 {
				t.Fatal(suggestion)
			}
			season := contract.Season{Number: 2, Episodes: []contract.Episode{{ProviderID: 103, Number: 3}, {ProviderID: 104, Number: 4}}}
			m := contract.Media{TMDBID: 42, Kind: "series", SeasonNumber: 2, EpisodeNumber: 4, AbsoluteEpisodeID: 104, AbsoluteStart: 1, AbsoluteGroup: testGroupKey}
			if s.verifyAbsoluteOrder(t.Context(), m, season) != nil || searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule()).Absolute != 4 {
				t.Fatal("double offset")
			}
			m.EpisodeNumber = 1
			if s.verifyAbsoluteOrder(t.Context(), m, season) == nil {
				t.Fatal("out-of-season episode accepted")
			}
		})
	}
}
