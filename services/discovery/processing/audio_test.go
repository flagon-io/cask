package processing

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAudioLanguageTags(t *testing.T) {
	var audio probeStream
	audio.Type, audio.Codec, audio.Channels = "audio", "aac", 2
	audio.Tags.Language = "POR-BR"
	sub := audio
	sub.Type, sub.Tags.Language = "subtitle", "eng"
	bad := audio
	bad.Tags.Language, bad.Codec = "eng", "unknown"
	silent := audio
	silent.Tags.Language, silent.Channels = "eng", 0
	streams := []probeStream{audio, sub, bad, silent}
	for _, want := range []string{"", "pt", "pt-BR", "por"} {
		if !hasAudioLanguages(streams, want) {
			t.Fatal(want)
		}
	}
	for _, want := range []string{"pt-PT", "eng", "pt,en", "pt,", "und", "zxx", "mul", "pt,mis", "pt,pt,pt,pt,pt,pt,pt,pt,pt"} {
		if hasAudioLanguages(streams, want) {
			t.Fatal(want)
		}
	}
}

func TestOriginalAudioCodes(t *testing.T) {
	var stream probeStream
	stream.Type, stream.Codec, stream.Channels = "audio", "aac", 2
	for tag, code := range map[string]string{"isl": "is", "ice": "is", "ben": "bn", "fas": "fa", "ell": "el", "geo": "ka", "kat": "ka", "tam": "ta", "slo": "sk", "sqi": "sq", "uzb": "uz", "tgl": "tl"} {
		stream.Tags.Language = tag
		if !hasAudioLanguages([]probeStream{stream}, code) || hasAudioLanguages([]probeStream{stream}, "original") {
			t.Fatal(tag, code)
		}
	}
}

func TestAudioLanguageCommentary(t *testing.T) {
	for _, label := range []string{
		`"disposition":{"comment":1}`,
		`"tags":{"language":"eng","title":"Director's Commentary · private"}`,
		`"tags":{"language":"eng","handler_name":"Audio Commentary"}`,
		`"tags":{"language":"eng","title":"Audiokommentar"}`,
	} {
		raw := `{"streams":[{"codec_type":"video","width":1280,"height":720},{"codec_type":"audio","codec_name":"aac","channels":2,` + label + `}]}`
		probe, err := decodeStreams([]byte(raw))
		if err != nil || len(probe.Streams) != 2 {
			t.Fatal(err)
		}
		probe.Streams[1].Tags.Language = "eng"
		video, err := classifyVideo(probe.Streams)
		if err != nil || len(video.Tracks) != 1 || !video.Tracks[0].Commentary || video.RecognizedAudio() || hasAudioLanguages(probe.Streams, "en") {
			t.Fatal(label, err)
		}
		b, err := json.Marshal(video.Tracks)
		if err != nil || strings.Contains(string(b), "private") {
			t.Fatal("leaked raw metadata")
		}
		videoStream := probe.Streams[0]
		videoStream.Codec = "h264"
		main := probe.Streams[1]
		main.Disposition.Comment = 0
		main.Tags.commentary = false
		out := []probeStream{videoStream, main}
		if validConversion(probe.Streams, out, false) {
			t.Fatal("lost commentary marker")
		}
		if !hasAudioLanguages(append(probe.Streams, main), "en") {
			t.Fatal("ignored main audio")
		}
	}
}
