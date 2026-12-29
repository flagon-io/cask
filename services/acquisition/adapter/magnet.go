package adapter

import (
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Only accept a single v1 info hash. Never forward provider URLs, web seeds,
// trackers, local paths or other untrusted instructions to the daemon.
func MagnetHash(raw string) string {
	if len(raw) > 8192 || !strings.HasPrefix(raw, "magnet:?") {
		return ""
	}
	q, err := url.ParseQuery(strings.TrimPrefix(raw, "magnet:?"))
	if err != nil || len(q["xt"]) != 1 {
		return ""
	}
	xt := strings.ToLower(q.Get("xt"))
	h, ok := strings.CutPrefix(xt, "urn:btih:")
	if !ok {
		return ""
	}
	if len(h) == 32 {
		b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h))
		if err != nil {
			return ""
		}
		h = hex.EncodeToString(b)
	}
	if _, err := hex.DecodeString(h); len(h) != 40 || err != nil {
		return ""
	}
	return h
}

func (s *delugeAdapter) TorrentAbsent(ctx context.Context, c Connection, hash string) bool {
	if hash == "" || MagnetHash("magnet:?xt=urn:btih:"+hash) != hash {
		return false
	}
	call, err := s.session(ctx, c)
	if err != nil {
		return false
	}
	var ids []string
	if call("core.get_session_state", []any{}, &ids) != nil || ids == nil {
		return false
	}
	for _, id := range ids {
		if len(id) != 40 || MagnetHash("magnet:?xt=urn:btih:"+id) == "" || strings.EqualFold(id, hash) {
			return false
		}
	}
	return true
}

func (s *delugeAdapter) SubmitMagnet(ctx context.Context, c Connection, hash string) contract.MovieResult {
	return s.SubmitMagnetTo(ctx, c, hash, "")
}

func (s *delugeAdapter) SubmitMagnetTo(ctx context.Context, c Connection, hash, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, hash, destination, nil, false)
}
func (s *delugeAdapter) SubmitTorrent(ctx context.Context, c Connection, t Torrent, destination string) contract.MovieResult {
	return s.addTorrent(ctx, c, t.hash, destination, t.data, false)
}
func (s *delugeAdapter) addTorrent(ctx context.Context, c Connection, hash, destination string, payload []byte, verifiedSeed bool) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Could not verify Deluge transfers. Test the connection and try again."}
	magnet := "magnet:?xt=urn:btih:" + hash
	if !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: destination}) || hash == "" || MagnetHash(magnet) != hash {
		return blocked
	}
	call, err := s.session(ctx, c)
	if err != nil {
		return blocked
	}
	options := map[string]any{}
	// Override only on creation. Never change daemon defaults or a queued torrent.
	if c.ProtectSeeding {
		options["stop_at_ratio"] = false
		options["remove_at_ratio"] = false
	}
	if verifiedSeed {
		options["download_location"] = destination
		options["move_completed"] = false
		options["seed_mode"] = true
		options["add_paused"] = false
	} else if destination != "" {
		// Preserve the daemon's incomplete folder if it moves completed files.
		var settings struct {
			Move *bool `json:"move_completed"`
		}
		if call("core.get_config_values", []any{[]string{"move_completed"}}, &settings) != nil || settings.Move == nil {
			return blocked
		}
		if *settings.Move {
			options["move_completed_path"] = destination
		} else {
			options["download_location"] = destination
		}
	}
	var ids []string
	if call("core.get_session_state", []any{}, &ids) != nil || ids == nil {
		return blocked
	}
	for _, id := range ids {
		if strings.EqualFold(id, hash) {
			return contract.MovieResult{Status: "blocked", Message: "This transfer already exists in Deluge. No changes made."}
		}
	}
	var added string
	method, args := "core.add_torrent_magnet", []any{magnet, options}
	if payload != nil {
		method, args = "core.add_torrent_file", []any{hash + ".torrent", base64.StdEncoding.EncodeToString(payload), options}
	}
	if call(method, args, &added) != nil || !strings.EqualFold(added, hash) {
		return contract.MovieResult{Status: "needs_review", Message: "Deluge did not confirm the transfer. Check the queue before taking further action."}
	}
	return contract.MovieResult{Status: "submitted", Message: "Sent to Deluge. Follow progress in Activity.", Hash: hash}
}
