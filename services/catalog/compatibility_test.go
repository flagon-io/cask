package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestCompatibilityBoundaries(t *testing.T) {
	format := contract.PlaybackFormat{SegmentSeconds: segmentSeconds, DurationSeconds: 2 * segmentSeconds}
	for _, test := range []struct {
		setting, segment, byteRange string
		status                      int
	}{
		{"false", "0", "", 415},
		{"typo", "0", "", 415},
		{"true", "-1", "", 416},
		{"true", "4294967296", "", 416},
		{"true", "2", "", 416},
		{"true", "1", "bytes=0-99", 416},
		{"true", "1", "", 200},
		{"", "0", "", 200},
	} {
		t.Setenv("CASK_PLAYBACK_TRANSCODE", test.setting)
		r := httptest.NewRequest(http.MethodHead, "/stream?segment="+test.segment, nil)
		r.Header.Set("Range", test.byteRange)
		w := httptest.NewRecorder()
		serveSegment(w, r, nil, format)
		if w.Code != test.status || w.Body.Len() != 0 {
			t.Fatal(test, w.Code, w.Body.Len())
		}
	}
}

func TestCancelQueuedConversion(t *testing.T) {
	for range cap(conversionSlots) {
		conversionSlots <- struct{}{}
		defer func() { <-conversionSlots }()
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := encodeSegment(ctx, nil, 0, conversionOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
