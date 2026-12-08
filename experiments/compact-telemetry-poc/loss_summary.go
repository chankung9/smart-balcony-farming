package telemetry

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
)

const (
	lossSummaryMagic    = "LSS1"
	lossSummarySlotSize = 4096
	maxSummaryRanges    = 64
)

type lossCategory uint8

const (
	lossCategoryEvicted lossCategory = iota
	lossCategoryRejected
	lossCategoryInterrupted
	lossCategoryCorruption
	lossCategoryOther
	lossCategoryCount
)

type LossLedgerSummary struct {
	Epoch                        uint64                       `json:"epoch"`
	Compactions                  uint64                       `json:"compactions"`
	CompactedEntries             uint64                       `json:"compacted_entries"`
	CompactedIdentityReferences  uint64                       `json:"compacted_identity_references"`
	KnownLostRecords             uint64                       `json:"known_lost_records"`
	UnknownOutcomeEvents         uint64                       `json:"unknown_outcome_events"`
	KnownLostByCategoryPriority  [lossCategoryCount][5]uint64 `json:"known_lost_by_category_priority"`
	UnknownByCategoryPriority    [lossCategoryCount][5]uint64 `json:"unknown_by_category_priority"`
	SequenceRanges               []LossRange                  `json:"sequence_ranges,omitempty"`
	SequenceRangeDetailTruncated bool                         `json:"sequence_range_detail_truncated,omitempty"`
	FirstSequence                uint64                       `json:"first_sequence,omitempty"`
	LastSequence                 uint64                       `json:"last_sequence,omitempty"`
}

type lossSummaryStore struct {
	file         *os.File
	slot         int
	generation   uint64
	summary      LossLedgerSummary
	valid        [2]bool
	slots        [2]LossLedgerSummary
	writeOps     uint64
	bytesWritten int64
	syncOps      uint64
	faultHook    func(string) error
}

func openLossSummary(dir string) (*lossSummaryStore, error) {
	path := filepath.Join(dir, "loss-summary.bin")
	_, statErr := os.Stat(path)
	created := errors.Is(statErr, os.ErrNotExist)
	if statErr != nil && !created {
		return nil, fmt.Errorf("inspect loss summary path: %w", statErr)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open loss summary: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	store := &lossSummaryStore{file: file}
	if info.Size() == 0 {
		if !created {
			_ = file.Close()
			return nil, fmt.Errorf("existing loss summary is empty")
		}
		if err := file.Truncate(2 * lossSummarySlotSize); err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("allocate loss summary slots: %w", err)
		}
		store.summary = LossLedgerSummary{}
		store.slot = 0
		store.generation = 1
		if err := store.writeSlot(0, 1, store.summary); err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("initialize loss summary: %w", err)
		}
		store.valid[0] = true
		store.slots[0] = store.summary
		if err := syncDirectory(dir); err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("synchronize loss-summary directory entry: %w", err)
		}
		return store, nil
	}
	if info.Size() != 2*lossSummarySlotSize {
		_ = file.Close()
		return nil, fmt.Errorf("loss summary has invalid size %d", info.Size())
	}
	var generations [2]uint64
	for slot := 0; slot < 2; slot++ {
		raw := make([]byte, lossSummarySlotSize)
		n, readErr := file.ReadAt(raw, int64(slot*lossSummarySlotSize))
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			_ = file.Close()
			return nil, fmt.Errorf("read loss-summary slot: %w", readErr)
		}
		summary, generation, blank, decodeErr := decodeLossSummarySlot(raw[:n])
		if decodeErr == nil && !blank {
			store.valid[slot] = true
			store.slots[slot] = summary
			generations[slot] = generation
		}
	}
	chosen := -1
	for slot := 0; slot < 2; slot++ {
		if store.valid[slot] && (chosen < 0 || generations[slot] > generations[chosen]) {
			chosen = slot
		}
	}
	if chosen < 0 {
		_ = file.Close()
		return nil, fmt.Errorf("both loss-summary slots are invalid")
	}
	if store.valid[0] && store.valid[1] {
		lower, upper := generations[0], generations[1]
		if lower > upper {
			lower, upper = upper, lower
		}
		if upper-lower != 1 || store.slots[chosen].Epoch < store.slots[1-chosen].Epoch {
			_ = file.Close()
			return nil, fmt.Errorf("loss-summary slots have invalid generation or epoch ordering")
		}
	}
	if (generations[chosen]-1)%2 != uint64(chosen) {
		_ = file.Close()
		return nil, fmt.Errorf("loss-summary generation and slot parity disagree")
	}
	store.slot = chosen
	store.generation = generations[chosen]
	store.summary = store.slots[chosen]
	return store, nil
}

func encodeLossSummarySlot(summary LossLedgerSummary, generation uint64) ([]byte, error) {
	if generation == 0 || summary.Epoch > summary.Compactions {
		return nil, fmt.Errorf("invalid loss-summary counters")
	}
	payload, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	const headerBytes = 16
	size := headerBytes + len(payload) + 4
	if size > lossSummarySlotSize {
		return nil, fmt.Errorf("loss summary requires %d bytes; slot limit is %d", size, lossSummarySlotSize)
	}
	data := make([]byte, size)
	copy(data[:4], lossSummaryMagic)
	binary.LittleEndian.PutUint64(data[4:12], generation)
	binary.LittleEndian.PutUint32(data[12:16], uint32(len(payload)))
	copy(data[16:], payload)
	binary.LittleEndian.PutUint32(data[size-4:], crc32.ChecksumIEEE(data[:size-4]))
	return data, nil
}

func decodeLossSummarySlot(raw []byte) (LossLedgerSummary, uint64, bool, error) {
	if len(raw) == 0 || allZero(raw) {
		return LossLedgerSummary{}, 0, true, nil
	}
	const headerBytes = 16
	if len(raw) < headerBytes+4 || string(raw[:4]) != lossSummaryMagic {
		return LossLedgerSummary{}, 0, false, fmt.Errorf("invalid loss-summary header")
	}
	generation := binary.LittleEndian.Uint64(raw[4:12])
	payloadBytes := int(binary.LittleEndian.Uint32(raw[12:16]))
	end := headerBytes + payloadBytes
	if generation == 0 || payloadBytes < 2 || end+4 > len(raw) {
		return LossLedgerSummary{}, generation, false, fmt.Errorf("invalid loss-summary lengths or generation")
	}
	expected := binary.LittleEndian.Uint32(raw[end : end+4])
	if crc32.ChecksumIEEE(raw[:end]) != expected {
		return LossLedgerSummary{}, generation, false, fmt.Errorf("loss-summary checksum mismatch")
	}
	var summary LossLedgerSummary
	if err := json.Unmarshal(raw[headerBytes:end], &summary); err != nil {
		return LossLedgerSummary{}, generation, false, err
	}
	if summary.Epoch > summary.Compactions || len(summary.SequenceRanges) > maxSummaryRanges {
		return LossLedgerSummary{}, generation, false, fmt.Errorf("invalid loss-summary counters or ranges")
	}
	return summary, generation, false, nil
}

func (s *lossSummaryStore) writeSlot(slot int, generation uint64, summary LossLedgerSummary) error {
	data, err := encodeLossSummarySlot(summary, generation)
	if err != nil {
		return err
	}
	if s.faultHook != nil {
		if err := s.faultHook("before-loss-summary-slot-write"); err != nil {
			return err
		}
	}
	bytesWritten, writeOps, err := writeAtFullCount(s.file, data, int64(slot*lossSummarySlotSize))
	s.bytesWritten += bytesWritten
	s.writeOps += writeOps
	if err != nil {
		return err
	}
	if s.faultHook != nil {
		if err := s.faultHook("before-loss-summary-sync"); err != nil {
			return err
		}
	}
	s.syncOps++
	if err := s.file.Sync(); err != nil {
		return err
	}
	return nil
}

func (s *lossSummaryStore) Commit(summary LossLedgerSummary, afterFirstSlot func() error) error {
	if s.generation > math.MaxUint64-2 {
		return fmt.Errorf("loss-summary generation is exhausted")
	}
	firstSlot := 1 - s.slot
	firstGeneration := s.generation + 1
	if err := s.writeSlot(firstSlot, firstGeneration, summary); err != nil {
		return err
	}
	s.valid[firstSlot] = true
	s.slots[firstSlot] = summary
	s.slot = firstSlot
	s.generation = firstGeneration
	s.summary = summary
	if afterFirstSlot != nil {
		if err := afterFirstSlot(); err != nil {
			return err
		}
	}

	secondSlot := 1 - s.slot
	secondGeneration := s.generation + 1
	if err := s.writeSlot(secondSlot, secondGeneration, summary); err != nil {
		return err
	}
	s.valid[secondSlot] = true
	s.slots[secondSlot] = summary
	s.slot = secondSlot
	s.generation = secondGeneration
	return nil
}

func (s *lossSummaryStore) EnsureRedundant() error {
	if s.valid[0] && s.valid[1] && reflect.DeepEqual(s.slots[0], s.slots[1]) {
		return nil
	}
	return s.Commit(s.summary, nil)
}

func (s *lossSummaryStore) Snapshot() LossLedgerSummary {
	summary := s.summary
	summary.SequenceRanges = append([]LossRange(nil), summary.SequenceRanges...)
	return summary
}

func (s *lossSummaryStore) StoredBytes() (int64, error) {
	info, err := s.file.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (s *lossSummaryStore) Close() error {
	return s.file.Close()
}

func lossCategoryFor(entry LossLedgerEntry) (lossCategory, bool) {
	switch entry.Kind {
	case "capacity_eviction_complete":
		return lossCategoryEvicted, true
	case "rejected_incoming":
		return lossCategoryRejected, true
	case "interrupted_buffered_allocation":
		return lossCategoryInterrupted, true
	case "corrupt_or_incomplete_frame", "unrecoverable_segment_name", "protected_state_recovery",
		"interrupted_sequence_gap", "loss_ledger_interruption":
		return lossCategoryCorruption, true
	case "capacity_eviction_intent", "capacity_eviction_cancelled":
		return 0, false
	default:
		return lossCategoryOther, true
	}
}

func lossPriorityIndex(priority RetentionPriority) int {
	if priority.valid() {
		return int(priority)
	}
	return 0
}

func aggregateLossEntry(summary *LossLedgerSummary, entry LossLedgerEntry) {
	summary.CompactedEntries++
	summary.CompactedIdentityReferences += uint64(len(entry.Records) + len(entry.IncomingRecords))
	category, count := lossCategoryFor(entry)
	if count {
		priority := lossPriorityIndex(entry.Priority)
		known := entry.KnownLostRecords
		if entry.Kind == "rejected_incoming" || entry.Kind == "interrupted_buffered_allocation" {
			known = uint64(len(entry.Records))
		}
		summary.KnownLostRecords += known
		summary.KnownLostByCategoryPriority[category][priority] += known
		if entry.UnknownCount {
			summary.UnknownOutcomeEvents++
			summary.UnknownByCategoryPriority[category][priority]++
		}
	}
	for _, identity := range append(append([]LostRecordIdentity(nil), entry.Records...), entry.IncomingRecords...) {
		addSummaryRange(summary, LossRange{First: identity.Sequence, Last: identity.Sequence})
	}
	for _, sequenceRange := range entry.Ranges {
		addSummaryRange(summary, sequenceRange)
	}
}

func addSummaryRange(summary *LossLedgerSummary, candidate LossRange) {
	if candidate.First == 0 || candidate.Last < candidate.First {
		return
	}
	if summary.FirstSequence == 0 || candidate.First < summary.FirstSequence {
		summary.FirstSequence = candidate.First
	}
	if candidate.Last > summary.LastSequence {
		summary.LastSequence = candidate.Last
	}
	if summary.SequenceRangeDetailTruncated {
		return
	}
	ranges := append(summary.SequenceRanges, candidate)
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i].First == ranges[j].First {
			return ranges[i].Last < ranges[j].Last
		}
		return ranges[i].First < ranges[j].First
	})
	merged := ranges[:0]
	for _, item := range ranges {
		if len(merged) == 0 || (merged[len(merged)-1].Last != math.MaxUint64 &&
			item.First > merged[len(merged)-1].Last+1) {
			merged = append(merged, item)
			continue
		}
		if item.Last > merged[len(merged)-1].Last {
			merged[len(merged)-1].Last = item.Last
		}
	}
	if len(merged) > maxSummaryRanges {
		summary.SequenceRanges = append([]LossRange(nil), merged[:maxSummaryRanges]...)
		summary.SequenceRangeDetailTruncated = true
		return
	}
	summary.SequenceRanges = append([]LossRange(nil), merged...)
}
