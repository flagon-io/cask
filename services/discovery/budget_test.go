package discovery

import (
	"github.com/flagon-io/cask/services/discovery/contract"
	"testing"
)

func TestDriveBudget(t *testing.T) {
	const gib = 1 << 30
	for _, tc := range []struct {
		pct, cap, leave int
		total, expected uint64
	}{
		{50, 0, 0, 100 * gib, 50 * gib},
		{50, 0, 0, 101, 51},
		{50, 0, 70, 100 * gib, 70 * gib},
		{50, 25, 10, 100 * gib, 75 * gib},
		{0, 200, 0, 100 * gib, 0},
		{0, 0, 7, 0, 7 * gib},
		{50, 0, 0, 0, ^uint64(0)},
	} {
		v := contract.ReserveSettings{Reserve: contract.Reserve{GiB: tc.leave, MaxUsedPercent: tc.pct, MaxUsedGiB: tc.cap}}
		if got := reserveFloor(v, tc.total); got != tc.expected {
			t.Fatal(tc, got)
		}
	}
	s := &Service{roots: importRoots{remote: "/downloads"}}
	for _, bad := range []int{-1, 101} {
		if _, err := s.saveReserve(contract.ReserveSettings{Reserve: contract.Reserve{MaxUsedPercent: bad}}); err == nil {
			t.Fatal("invalid limit accepted")
		}
	}
	v, err := s.saveReserve(contract.ReserveSettings{Reserve: contract.Reserve{MaxUsedPercent: 50}})
	if err != nil || v.Revision != 1 || v.MaxUsedPercent != 50 {
		t.Fatal(v, err)
	}
	if _, err := s.saveReserve(contract.ReserveSettings{}); err == nil {
		t.Fatal("stale update accepted")
	}
}
