package discovery

import (
	"math"
	"testing"

	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestReserveBudget(t *testing.T) {
	const reserve = 10
	for _, tc := range []struct {
		name                                      string
		shared                                    bool
		downloadDevice, downloadFree, libraryFree uint64
		needs                                     []spaceNeed
		want                                      string
	}{
		{"copy at boundary", false, 1, 30, 30, []spaceNeed{{bytes: 10, usenet: false}}, ""},
		{"copy charges twice", false, 1, 29, 29, []spaceNeed{{bytes: 10, usenet: false}}, capacityLow},
		{"separate disks", false, 2, 20, 20, []spaceNeed{{bytes: 10, usenet: false}}, ""},
		{"download disk full", false, 2, 19, 100, []spaceNeed{{bytes: 10, usenet: false}}, capacityLow},
		{"media disk full", false, 2, 100, 19, []spaceNeed{{bytes: 10, usenet: false}}, capacityLow},
		{"shared conversion needs output space", true, 1, 29, 29, []spaceNeed{{bytes: 10, conversion: true}}, capacityLow},
		{"shared hardlink", true, 1, 20, 20, []spaceNeed{{bytes: 10, usenet: false}}, ""},
		{"shared usenet folder", true, 1, 20, 20, []spaceNeed{{bytes: 10, usenet: true}}, ""},
		{"shared device mismatch", true, 2, 20, 20, []spaceNeed{{bytes: 10, usenet: false}}, capacityUnknown},
		{"unavailable", false, 0, 0, 100, []spaceNeed{{bytes: 10, usenet: false}}, capacityUnknown},
		{"missing size", false, 2, 20, 20, []spaceNeed{{bytes: 0, usenet: false}}, capacityUnknown},
		{"outstanding transfers", true, 1, 20, 20, []spaceNeed{{bytes: 5, usenet: true}, {bytes: 6, usenet: false}}, capacityLow},
		{"cannot overflow", false, 1, math.MaxUint64, math.MaxUint64, []spaceNeed{{bytes: math.MaxInt64, usenet: false}}, capacityLow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roots := importRoots{downloads: "/data/torrents", library: "/data/media", shared: tc.shared}
			var usenet bool
			result := checkBudget(roots, reserve, tc.needs, func(path string) (processing.Volume, bool) {
				switch path {
				case roots.library:
					return processing.Volume{Device: 1, Free: tc.libraryFree}, true
				case "/data/usenet/complete":
					usenet = true
				case roots.downloads:
				default:
					t.Fatal(path)
				}
				return processing.Volume{Device: tc.downloadDevice, Free: tc.downloadFree}, tc.downloadDevice != 0
			})
			if result != tc.want || usenet != tc.needs[0].usenet {
				t.Fatalf("result %q, used Usenet mount %t", result, usenet)
			}
		})
	}
}

func TestPendingSpaceChargesOncePerClientTransfer(t *testing.T) {
	pack := fulfillmentJob{ExpectedBytes: 200, Hash: "abc", ClientBinding: "client1"}
	pack.Display.Status = "waiting"
	jobs := map[string]fulfillmentJob{"ep1": pack, "ep2": pack}
	pack.ClientBinding = "client2"
	pack.Display.Status = "importing"
	jobs["other-client"] = pack
	pack.Hash = "finished"
	pack.Display.Status = "imported"
	jobs["finished"] = pack
	pack.Hash = "restore"
	pack.Display.Status = "waiting"
	pack.Restoring = true
	jobs["restore"] = pack
	needs := pendingSpace(jobs, "new", fulfillmentJob{ExpectedBytes: 20, Usenet: true})
	if len(needs) != 3 || needs[0] != (spaceNeed{bytes: 20, usenet: true}) || needs[1].bytes+needs[2].bytes != 400 {
		t.Fatal(needs)
	}
}
