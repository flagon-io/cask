package acquisition

import (
	"context"
	"path"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Resolve the opaque queue ID in a fresh Deluge observation. Never accept
// paths or torrent hashes from an operator and never submit or change a job.
func (s *Service) existingDeluge(ctx context.Context, in contract.ExistingTransfer) (contract.DelugeSnapshot, error) {
	var none contract.DelugeSnapshot
	c, ok := s.connection(in.ClientID)
	if !ok || !c.Enabled || c.Kind != "deluge" || !receiptKey.MatchString(in.TransferID) {
		return none, fail(409, "Check the selected Deluge connection.")
	}
	driver, _, _ := s.registry.Get(c.Kind)
	reader, ok := driver.(adapter.Observer)
	if !ok {
		return none, fail(409, "Cannot read this queue.")
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	rows, _, err := reader.Observe(ctx, c.driverConnection())
	if err != nil {
		return none, fail(503, "Cannot read the Deluge queue.")
	}
	for _, row := range rows {
		if adapter.OpaqueID(c.ID, row.Identity) != in.TransferID {
			continue
		}
		if row.Progress == nil || *row.Progress != 1 || (row.Status != "seeding" && row.Status != "paused") {
			break
		}
		return s.delugeSnapshot(ctx, c, row.Identity)
	}
	return none, fail(409, "Select a complete Deluge transfer with identifiable video files.")
}

func (s *Service) delugeSnapshot(ctx context.Context, c savedConnection, hash string) (contract.DelugeSnapshot, error) {
	lookup := contract.TransferLookup{SelectedDeluge: true, ClientID: c.ID, ClientRevision: c.Revision, ClientBinding: c.binding(), Hash: hash}
	file := s.transferFile(ctx, lookup)
	switch {
	case file.Status == "ready":
		return contract.DelugeSnapshot{Lookup: lookup, File: file, Filename: adapter.CleanTitle(c.driverConnection(), path.Base(file.Path))}, nil
	case file.Status == "ambiguous" && len(file.Videos) > 1:
		return contract.DelugeSnapshot{Lookup: lookup, File: file}, nil
	}
	return contract.DelugeSnapshot{}, fail(409, "Select a complete Deluge transfer with identifiable video files.")
}
