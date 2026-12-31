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
	reader, ok := driver.(adapter.DelugeQueueReader)
	if !ok {
		return none, fail(409, "Cannot read this queue.")
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	rows, err := reader.CompletedQueue(ctx, c.driverConnection())
	if err != nil {
		return none, fail(503, "Cannot read the Deluge queue.")
	}
	for hash := range rows {
		if adapter.OpaqueID(c.ID, hash) == in.TransferID {
			return s.delugeSnapshot(ctx, c, hash)
		}
	}
	return none, fail(409, "Select a complete Deluge transfer with identifiable video files.")
}

func (s *Service) delugeSnapshot(ctx context.Context, c savedConnection, hash string) (contract.DelugeSnapshot, error) {
	lookup := delugeLookup(c, hash)
	return delugeVideoSnapshot(c, lookup, s.transferFile(ctx, lookup))
}

func delugeLookup(c savedConnection, hash string) contract.TransferLookup {
	return contract.TransferLookup{SelectedDeluge: true, ClientID: c.ID, ClientRevision: c.Revision, ClientBinding: c.binding(), Hash: hash}
}

func delugeVideoSnapshot(c savedConnection, lookup contract.TransferLookup, file contract.TransferFile) (contract.DelugeSnapshot, error) {
	switch {
	case file.Status == "ready":
		return contract.DelugeSnapshot{Lookup: lookup, File: file, Filename: adapter.CleanTitle(c.driverConnection(), path.Base(file.Path))}, nil
	case file.Status == "ambiguous" && len(file.Videos) > 1:
		return contract.DelugeSnapshot{Lookup: lookup, File: file}, nil
	}
	return contract.DelugeSnapshot{}, fail(409, "Select a complete Deluge transfer with identifiable video files.")
}
