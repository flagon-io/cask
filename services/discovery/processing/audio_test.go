package processing

import "testing"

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
