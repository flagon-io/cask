package discovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Schema zero is the original unversioned format. Validate serialized bytes
// before replacing a file and when opening it again.
const stateSchema = 1

// ErrStateUnavailable distinguishes unreadable or unsupported files from configuration errors.
var ErrStateUnavailable = errors.New("discovery state unavailable")

var errState = errors.New("invalid discovery state")

func decodeState(data []byte) (state, error) {
	st := state{Requests: []contract.Request{}, Policy: defaultPolicy()}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	// A null document must never become an empty installation.
	if err := dec.Decode(&st); err != nil {
		// Decoder errors can contain private field names or values.
		if strings.HasPrefix(err.Error(), "json: unknown field") {
			return state{}, errors.New("invalid discovery state (unknown field, check image version)")
		}
		return state{}, errors.New("invalid discovery state (JSON)")
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) || dec.Decode(new(any)) != io.EOF {
		return state{}, errState
	}
	section := ""
	switch {
	case st.Schema < 0 || st.Schema > stateSchema:
		section = "schema_version"
	case !st.Cleanup.valid():
		section = "library_retention"
	case !validBlocks(st.Blocklist):
		section = "blocklist"
	case !validWatchlists(st.Watchlists):
		section = "watchlists"
	case !st.validWatchAccounts():
		section = "watch_accounts"
	case !validSavedState(st.Saved):
		section = "saved_searches"
	case !validEncoder(st.Encoder):
		section = "encoder"
	case st.Conversions.Revision < 0:
		section = "conversions"
	case st.Reserve.Revision < 0 || !validStorageBudget(st.Reserve):
		section = "storage_reserve"
	case !validChecks(st.Checks):
		section = "file_checks"
	case !validToken(st.Token):
		section = "token"
	case len(st.Requests) > maxRequests:
		section = "requests"
	case len(st.Outbox) > maxOutbox:
		section = "outbox"
	case !validRequestPolicy(st.Policy):
		section = "policy"
	case !validSubtitleProfiles(st.SubtitleProfiles):
		section = "subtitle_profiles"
	case !validProfiles(st.Profiles):
		section = "quality_profiles"
	case !st.Rotation.valid():
		section = "worker_rotation"
	case !validFeedState(st.Feeds):
		section = "feeds"
	case !validLocalImports(st.LocalImports):
		section = "local_imports"
	case !validFulfillmentState(st):
		section = "fulfillment"
	default:
		return st, nil
	}
	return state{}, errors.New("invalid discovery state (" + section + ")")
}

// Preserve the validated startup image before the first write of each run.
// Never automatically replay old dispatches, approvals or cleanup decisions.
func snapshotState(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil || len(data) > maxStateBytes {
		return errState
	}
	if _, err := decodeState(data); err != nil {
		return err
	}
	previous := path + ".previous"
	if err := os.Rename(previous, path+".older"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeState(previous, data)
}

func writeState(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".discovery-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
