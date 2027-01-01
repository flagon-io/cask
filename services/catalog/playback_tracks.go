package catalog

import (
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Share stream ordering and labels between pinned local files and verified
// transfer ranges. Never forward arbitrary container titles to the browser.
const playbackProbeFields = "format=duration:stream=index,codec_type,codec_name,channels:stream_tags=language,title,handler_name:stream_disposition=attached_pic,forced,hearing_impaired,default,comment,visual_impaired,descriptions"

type playbackProbe struct {
	Format  struct{ Duration string }
	Streams []struct {
		Index, Channels int
		Type            string `json:"codec_type"`
		Codec           string `json:"codec_name"`
		Tags            struct {
			Language, Title string
			Handler         string `json:"handler_name"`
		}
		Disposition struct {
			Forced, Default, Comment, Descriptions int
			SDH                                    int `json:"hearing_impaired"`
			Cover                                  int `json:"attached_pic"`
			Visual                                 int `json:"visual_impaired"`
		}
	}
}

func (p playbackProbe) tracks(out *contract.PlaybackFormat) {
	for _, st := range p.Streams {
		d := st.Disposition
		if st.Type == "video" && d.Cover == 0 && out.Video == "" {
			out.Video = st.Codec
		}
		if st.Type != "audio" || len(out.AudioTracks) >= 32 {
			continue
		}
		if out.Audio == "" {
			out.Audio = st.Codec
		}
		lang := strings.ToLower(st.Tags.Language)
		if !subtitleLanguage.MatchString(lang) {
			lang = "und"
		}
		out.AudioTracks = append(out.AudioTracks, contract.PlaybackAudioTrack{
			Number: len(out.AudioTracks) + 1, Language: lang, Codec: st.Codec, Channels: st.Channels,
			Default: d.Default != 0, Commentary: d.Comment != 0 || medianame.Commentary(st.Tags.Title, st.Tags.Handler),
			Descriptive: d.Visual != 0 || d.Descriptions != 0,
		})
	}
}
