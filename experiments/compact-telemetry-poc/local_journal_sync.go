package telemetry

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	syncAcknowledgementDirectory = "acknowledgements"
	syncAcknowledgementMagic     = "ACK1"
	syncAcknowledgementSize      = 32
)

func syncAcknowledgementPath(dir string, sequence uint64) string {
	return filepath.Join(dir, syncAcknowledgementDirectory, fmt.Sprintf("ack-%020d.bin", sequence))
}

func encodeSyncAcknowledgement(record Record) ([]byte, error) {
	if record.Sequence == 0 {
		return nil, fmt.Errorf("acknowledged record sequence must be nonzero")
	}
	id, err := uuidBytes(record.ID)
	if err != nil {
		return nil, fmt.Errorf("encode acknowledged record identity: %w", err)
	}
	data := make([]byte, syncAcknowledgementSize)
	copy(data[:4], syncAcknowledgementMagic)
	binary.LittleEndian.PutUint64(data[4:12], record.Sequence)
	copy(data[12:28], id[:])
	binary.LittleEndian.PutUint32(data[28:32], crc32.ChecksumIEEE(data[:28]))
	return data, nil
}

func decodeSyncAcknowledgement(data []byte) (AllocatedIdentity, error) {
	if len(data) != syncAcknowledgementSize || string(data[:4]) != syncAcknowledgementMagic {
		return AllocatedIdentity{}, fmt.Errorf("invalid synchronization acknowledgement marker")
	}
	if crc32.ChecksumIEEE(data[:28]) != binary.LittleEndian.Uint32(data[28:32]) {
		return AllocatedIdentity{}, fmt.Errorf("synchronization acknowledgement checksum mismatch")
	}
	var id [16]byte
	copy(id[:], data[12:28])
	identity := AllocatedIdentity{
		Sequence: binary.LittleEndian.Uint64(data[4:12]),
		ID:       formatUUID(id),
	}
	if identity.Sequence == 0 {
		return AllocatedIdentity{}, fmt.Errorf("synchronization acknowledgement has a zero sequence")
	}
	return identity, nil
}

func (j *LocalJournal) recoverSyncAcknowledgements() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.recoverSyncAcknowledgementsLocked()
}

func (j *LocalJournal) recoverSyncAcknowledgementsLocked() error {
	acknowledgements, err := j.loadSyncAcknowledgementsLocked()
	if err != nil {
		return err
	}
	if len(acknowledgements) == 0 {
		return nil
	}
	retained, err := j.retainedRecordsLocked()
	if err != nil {
		return err
	}
	changed := false
	for sequence, identity := range acknowledgements {
		entry, ok := retained[sequence]
		if !ok {
			if err := os.Remove(syncAcknowledgementPath(j.dir, sequence)); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove stale acknowledgement for sequence %d: %w", sequence, err)
			}
			delete(acknowledgements, sequence)
			changed = true
			continue
		}
		if entry.Record.ID != identity.ID {
			return fmt.Errorf("acknowledgement identity conflicts with retained sequence %d", sequence)
		}
	}
	if changed {
		if err := syncDirectory(filepath.Join(j.dir, syncAcknowledgementDirectory)); err != nil {
			return fmt.Errorf("synchronize stale acknowledgement cleanup: %w", err)
		}
	}
	return j.reclaimAcknowledgedSegmentsLocked(acknowledgements)
}

func (j *LocalJournal) loadSyncAcknowledgementsLocked() (map[uint64]AllocatedIdentity, error) {
	ackDir := filepath.Join(j.dir, syncAcknowledgementDirectory)
	entries, err := os.ReadDir(ackDir)
	if os.IsNotExist(err) {
		return map[uint64]AllocatedIdentity{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read synchronization acknowledgements: %w", err)
	}
	if err := cleanupSyncAcknowledgementTemps(ackDir, entries); err != nil {
		return nil, err
	}
	entries, err = os.ReadDir(ackDir)
	if err != nil {
		return nil, fmt.Errorf("read synchronization acknowledgements after temporary cleanup: %w", err)
	}
	acknowledgements := make(map[uint64]AllocatedIdentity, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, fmt.Errorf("acknowledgement directory contains unexpected directory %q", entry.Name())
		}
		name := entry.Name()
		if len(name) != len("ack-00000000000000000000.bin") ||
			name[:4] != "ack-" || filepath.Ext(name) != ".bin" {
			return nil, fmt.Errorf("invalid synchronization acknowledgement filename %q", name)
		}
		sequence, err := strconv.ParseUint(name[4:24], 10, 64)
		if err != nil || fmt.Sprintf("ack-%020d.bin", sequence) != name {
			return nil, fmt.Errorf("invalid synchronization acknowledgement filename %q", name)
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() != syncAcknowledgementSize {
			return nil, fmt.Errorf("invalid synchronization acknowledgement file %q", name)
		}
		data, err := os.ReadFile(filepath.Join(ackDir, name))
		if err != nil {
			return nil, fmt.Errorf("read synchronization acknowledgement %q: %w", name, err)
		}
		identity, err := decodeSyncAcknowledgement(data)
		if err != nil {
			return nil, fmt.Errorf("decode synchronization acknowledgement %q: %w", name, err)
		}
		if identity.Sequence != sequence {
			return nil, fmt.Errorf("synchronization acknowledgement filename and contents disagree")
		}
		acknowledgements[sequence] = identity
	}
	return acknowledgements, nil
}

func cleanupSyncAcknowledgementTemps(ackDir string, entries []os.DirEntry) error {
	removed := false
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "ack-") || !strings.HasSuffix(name, ".tmp") {
			continue
		}
		if len(name) != len("ack-")+20+len(".tmp") {
			return fmt.Errorf("invalid temporary synchronization acknowledgement filename %q", name)
		}
		sequence, err := strconv.ParseUint(name[4:24], 10, 64)
		if err != nil || fmt.Sprintf("ack-%020d.tmp", sequence) != name {
			return fmt.Errorf("invalid temporary synchronization acknowledgement filename %q", name)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("temporary acknowledgement is not a regular file %q", name)
		}
		if err := os.Remove(filepath.Join(ackDir, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove incomplete acknowledgement marker %q: %w", name, err)
		}
		removed = true
	}
	if removed {
		if err := syncDirectory(ackDir); err != nil {
			return fmt.Errorf("synchronize incomplete acknowledgement cleanup: %w", err)
		}
	}
	return nil
}

func (j *LocalJournal) retainedRecordsLocked() (map[uint64]LocalJournalEntry, error) {
	retained := make(map[uint64]LocalJournalEntry)
	deviceID := j.protected.State().DeviceID
	for _, priority := range allRetentionPriorities() {
		if err := j.stores[priority].ScanRecover(func(block Block) error {
			if block.Metadata.DeviceID != deviceID {
				return fmt.Errorf("block device identity differs from protected identity")
			}
			for _, record := range block.Records {
				if existing, ok := retained[record.Sequence]; ok {
					return fmt.Errorf("duplicate retained sequence %d has identities %s and %s",
						record.Sequence, existing.Record.ID, record.ID)
				}
				retained[record.Sequence] = LocalJournalEntry{
					Record: cloneRecord(record), Priority: priority,
				}
			}
			return nil
		}, func(fault SegmentFault) error {
			return j.addLoss(LossLedgerEntry{
				Kind: "corrupt_or_incomplete_frame", Reason: fault.Reason, Priority: priority,
				Segment: filepath.Join("telemetry-"+priority.String(), fault.Segment),
				Offset:  fault.Offset, FrameBytes: fault.FrameBytes,
				BoundaryKnown: fault.BoundaryKnown, UnknownIdentity: true, UnknownCount: true,
			})
		}); err != nil {
			return nil, fmt.Errorf("scan retained %s records: %w", priority, err)
		}
	}
	return retained, nil
}

func (j *LocalJournal) reclaimAcknowledgedSegmentsLocked(acknowledgements map[uint64]AllocatedIdentity) error {
	for _, priority := range allRetentionPriorities() {
		store := j.stores[priority]
		for _, path := range store.SegmentPaths() {
			var records []Record
			validSegment := true
			err := store.scanSegment(path, func(block Block) error {
				if block.Metadata.DeviceID != j.protected.State().DeviceID {
					validSegment = false
					return fmt.Errorf("block device identity differs from protected identity")
				}
				records = append(records, block.Records...)
				return nil
			}, false)
			if err != nil || !validSegment || len(records) == 0 {
				continue
			}
			allAcknowledged := true
			for _, record := range records {
				identity, ok := acknowledgements[record.Sequence]
				if !ok || identity.ID != record.ID {
					allAcknowledged = false
					break
				}
			}
			if !allAcknowledged {
				continue
			}
			if err := j.injectFault("before-sync-ack-segment-reclaim"); err != nil {
				return fmt.Errorf("reclaim acknowledged segment: %w", err)
			}
			if err := store.RemoveSegment(path); err != nil {
				return fmt.Errorf("reclaim acknowledged segment: %w", err)
			}
			for _, record := range records {
				if err := os.Remove(syncAcknowledgementPath(j.dir, record.Sequence)); err != nil && !os.IsNotExist(err) {
					return fmt.Errorf("remove acknowledgement for reclaimed sequence %d: %w", record.Sequence, err)
				}
				delete(acknowledgements, record.Sequence)
			}
			if err := syncDirectory(filepath.Join(j.dir, syncAcknowledgementDirectory)); err != nil {
				return fmt.Errorf("synchronize reclaimed acknowledgement markers: %w", err)
			}
		}
	}
	return nil
}

func (j *LocalJournal) PendingSyncRecords() ([]LocalJournalEntry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return nil, err
	}
	if err := j.recoverSyncAcknowledgementsLocked(); err != nil {
		return nil, err
	}
	acknowledgements, err := j.loadSyncAcknowledgementsLocked()
	if err != nil {
		return nil, err
	}
	retained, err := j.retainedRecordsLocked()
	if err != nil {
		return nil, err
	}
	entries := make([]LocalJournalEntry, 0, len(retained))
	for sequence, entry := range retained {
		if _, ok := acknowledgements[sequence]; !ok {
			entries = append(entries, entry)
		}
	}
	for sequence, identity := range acknowledgements {
		if record, ok := retained[sequence]; ok && record.Record.ID != identity.ID {
			return nil, fmt.Errorf("acknowledgement identity conflicts with retained sequence %d", sequence)
		}
	}
	sort.Slice(entries, func(i, k int) bool {
		return entries[i].Record.Sequence < entries[k].Record.Sequence
	})
	return entries, nil
}

func (j *LocalJournal) AcknowledgeSyncRecord(record Record) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return err
	}
	if err := record.Validate(); err != nil {
		return fmt.Errorf("validate acknowledged record: %w", err)
	}
	acknowledgements, err := j.loadSyncAcknowledgementsLocked()
	if err != nil {
		return err
	}
	if existing, ok := acknowledgements[record.Sequence]; ok {
		if existing.ID != record.ID {
			return fmt.Errorf("acknowledgement conflicts with existing sequence %d", record.Sequence)
		}
		return j.reclaimAcknowledgedSegmentsLocked(acknowledgements)
	}
	retained, err := j.retainedRecordsLocked()
	if err != nil {
		return err
	}
	stored, ok := retained[record.Sequence]
	if !ok || stored.Record.ID != record.ID {
		return fmt.Errorf("acknowledged record identity is not retained")
	}
	data, err := encodeSyncAcknowledgement(record)
	if err != nil {
		return err
	}
	if err := j.ensureTransientCapacity(int64(len(data))); err != nil {
		return fmt.Errorf("reserve persistent acknowledgement state: %w", err)
	}
	stats, err := j.statsLocked()
	if err != nil {
		return err
	}
	if stats.TemporaryBytes > int64(j.limits.MaxTemporaryBytes)-int64(len(data)) {
		return fmt.Errorf("acknowledgement marker would exceed the temporary storage limit")
	}
	ackDir := filepath.Join(j.dir, syncAcknowledgementDirectory)
	if _, err := os.Stat(ackDir); os.IsNotExist(err) {
		if err := os.Mkdir(ackDir, 0o700); err != nil {
			return fmt.Errorf("create acknowledgement directory: %w", err)
		}
		if err := syncDirectory(j.dir); err != nil {
			j.failed = true
			return fmt.Errorf("synchronize acknowledgement directory entry: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("inspect acknowledgement directory: %w", err)
	}
	if err := j.injectFault("before-sync-ack-marker-write"); err != nil {
		return fmt.Errorf("persist synchronization acknowledgement: %w", err)
	}
	path := syncAcknowledgementPath(j.dir, record.Sequence)
	temporaryPath := filepath.Join(ackDir, fmt.Sprintf("ack-%020d.tmp", record.Sequence))
	file, err := os.OpenFile(temporaryPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		j.failed = true
		return fmt.Errorf("create temporary synchronization acknowledgement: %w", err)
	}
	if err := writeFull(file, data); err != nil {
		_ = file.Close()
		j.failed = true
		return fmt.Errorf("write temporary synchronization acknowledgement: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		j.failed = true
		return fmt.Errorf("synchronize temporary acknowledgement contents: %w", err)
	}
	if err := file.Close(); err != nil {
		j.failed = true
		return fmt.Errorf("close temporary synchronization acknowledgement: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		j.failed = true
		return fmt.Errorf("publish synchronization acknowledgement: %w", err)
	}
	if err := syncDirectory(ackDir); err != nil {
		j.failed = true
		return fmt.Errorf("synchronize acknowledgement directory: %w", err)
	}
	acknowledgements[record.Sequence] = AllocatedIdentity{Sequence: record.Sequence, ID: record.ID}
	if err := j.observeTransientUsage(); err != nil {
		j.failed = true
		return fmt.Errorf("account persisted acknowledgement storage: %w", err)
	}
	if err := j.injectFault("after-sync-ack-persist-before-reclaim"); err != nil {
		j.failed = true
		return fmt.Errorf("acknowledgement persisted but reclamation was interrupted: %w", err)
	}
	if err := j.reclaimAcknowledgedSegmentsLocked(acknowledgements); err != nil {
		j.failed = true
		return err
	}
	return j.observeTransientUsage()
}

func SynchronizeLocalJournal(
	ctx context.Context,
	client SyncClient,
	endpoint string,
	journal *LocalJournal,
	format string,
	batchSize int,
	policy RetryPolicy,
	scheduler RetryScheduler,
) (JournalSyncSummary, error) {
	if journal == nil || batchSize < 1 || batchSize > MaxBlockRecords {
		return JournalSyncSummary{}, fmt.Errorf("local journal and batch size are required")
	}
	journal.syncMu.Lock()
	defer journal.syncMu.Unlock()
	if _, err := journal.Flush(); err != nil {
		return JournalSyncSummary{}, fmt.Errorf("flush local journal before synchronization: %w", err)
	}
	pending, err := journal.PendingSyncRecords()
	if err != nil {
		return JournalSyncSummary{}, err
	}
	deviceID := journal.DeviceID()
	summary := JournalSyncSummary{SentRecords: uint64(len(pending))}
	for start := 0; start < len(pending); {
		batchMetadata := metadataFor(deviceID, pending[start].Record.Observation)
		end := start
		for end < len(pending) && end-start < batchSize &&
			metadataFor(deviceID, pending[end].Record.Observation) == batchMetadata {
			end++
		}
		group := pending[start:end]
		records := make([]Record, len(group))
		allowed := make(map[uint64]Record, len(group))
		for i, entry := range group {
			records[i] = entry.Record
			allowed[entry.Record.Sequence] = entry.Record
		}
		contentType, payload, err := EncodeSyncPayload(format, metadataFor(deviceID, records[0].Observation), records)
		if err != nil {
			return summary, fmt.Errorf("encode synchronization batch: %w", err)
		}
		batchID := fmt.Sprintf("%s-%d-%d", deviceID, records[0].Sequence, records[len(records)-1].Sequence)
		retry, err := client.SendWithRetry(ctx, endpoint, SyncRequest{
			Format: format, ContentType: contentType, DeviceID: deviceID,
			BatchID: batchID, Payload: payload,
		}, policy, scheduler)
		summary.RequestCount += uint64(retry.Attempts)
		summary.RetransmissionBytes += retry.RetryBytes
		if err != nil {
			return summary, err
		}
		accepted := make(map[uint64]bool, len(retry.Acknowledgement.AcceptedSequences))
		rejected := make(map[uint64]bool, len(retry.Acknowledgement.RejectedSequences))
		conflicted := make(map[uint64]bool, len(retry.Acknowledgement.ConflictedSequences))
		for _, sequence := range retry.Acknowledgement.AcceptedSequences {
			if _, ok := allowed[sequence]; !ok || accepted[sequence] {
				return summary, fmt.Errorf("receiver acknowledged invalid or duplicate sequence %d", sequence)
			}
			accepted[sequence] = true
		}
		for _, sequence := range retry.Acknowledgement.RejectedSequences {
			if _, ok := allowed[sequence]; !ok || rejected[sequence] || accepted[sequence] {
				return summary, fmt.Errorf("receiver rejected invalid or conflicting sequence %d", sequence)
			}
			rejected[sequence] = true
		}
		for _, sequence := range retry.Acknowledgement.ConflictedSequences {
			if !rejected[sequence] || conflicted[sequence] {
				return summary, fmt.Errorf("receiver reported an invalid identity conflict for sequence %d", sequence)
			}
			conflicted[sequence] = true
		}
		for _, record := range records {
			if accepted[record.Sequence] {
				if err := journal.AcknowledgeSyncRecord(record); err != nil {
					return summary, fmt.Errorf("persist accepted sequence %d: %w", record.Sequence, err)
				}
				summary.Acknowledged++
			}
		}
		start = end
	}
	remaining, err := journal.PendingSyncRecords()
	if err != nil {
		return summary, err
	}
	summary.RemainingRecords = uint64(len(remaining))
	return summary, nil
}
