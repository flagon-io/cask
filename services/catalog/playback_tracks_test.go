package catalog

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTransferAudioTrackOrder(t *testing.T) {
	data := []byte(`{"format":{"duration":"100"},"streams":[
 {"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}},
 {"codec_type":"audio","codec_name":"ac3","channels":2,"tags":{"language":"ENg","title":"Director commentary private"}},
 {"codec_type":"video","codec_name":"hevc"},
 {"codec_type":"subtitle","codec_name":"mov_text"},
 {"codec_type":"audio","codec_name":"eac3","channels":6,"tags":{"language":"deu"},"disposition":{"default":1}},
 {"codec_type":"audio","codec_name":"flac","tags":{"language":"invalid tag"},"disposition":{"visual_impaired":1}}]}`)
	f, ok := transferFormat(data)
	if !ok || f.Video != "hevc" || f.Audio != "ac3" || len(f.AudioTracks) != 3 {
		t.Fatal(f)
	}
	a, b, c := f.AudioTracks[0], f.AudioTracks[1], f.AudioTracks[2]
	if a.Number != 1 || !a.Commentary || a.Language != "eng" || b.Number != 2 || b.Channels != 6 || !b.Default || c.Language != "und" || !c.Descriptive {
		t.Fatal(f.AudioTracks)
	}
	out, _ := json.Marshal(f)
	if strings.Contains(string(out), "private") {
		t.Fatal("raw title exposed")
	}
}

func TestConversionSelection(t *testing.T) {
	for _, bad := range []string{"audio_track=-1", "audio_track=0", "audio_track=33", "audio_track=1?", "audio_track=01", "audio_track=1&audio_track=2", "quality=raw", "quality=480p&quality=360p"} {
		if _, ok := conversionRequest(httptest.NewRequest("GET", "/stream?"+bad, nil)); ok {
			t.Fatal("accepted", bad)
		}
	}
	for _, tc := range []struct{ query, mapping, width, rate string }{
		{"", "0:a:0?", "1280", "3M"},
		{"audio_track=1&quality=720p", "0:a:0", "1280", "3M"},
		{"audio_track=2&quality=480p", "0:a:1", "854", "1500k"},
		{"audio_track=32&quality=360p", "0:a:31", "640", "800k"},
	} {
		opts, ok := conversionRequest(httptest.NewRequest("GET", "/stream?"+tc.query, nil))
		args := strings.Join(segmentArguments("file", 0, 8, opts), " ")
		if !ok || !strings.Contains(args, "-map "+tc.mapping+" ") || !strings.Contains(args, "min("+tc.width+",iw)") || !strings.Contains(args, "-maxrate "+tc.rate+" ") {
			t.Fatal(tc)
		}
	}
}
