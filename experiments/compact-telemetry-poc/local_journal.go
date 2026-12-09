package telemetry

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

type RetentionPriority uint8

const (
	RetentionP1Critical RetentionPriority = iota + 1
	RetentionP2Actuator
	RetentionP3Routine
	RetentionP4Debug
)

func (p RetentionPriority) valid() bool {
	return p >= RetentionP1Critical && p <= RetentionP4Debug
}

func (p RetentionPriority) String() string {
	switch p {
	case RetentionP1Critical:
		return "P1"
	case RetentionP2Actuator:
		return "P2"
	case RetentionP3Routine:
		return "P3"
	case RetentionP4Debug:
		return "P4"
	default:
		return "unknown"
	}
}

type LocalJournalLimits struct {
	MaxBlockRecords        int
	MaxBlockBytes          int
	MaxSegmentBytes        int64
	MaxSegments            int
	MaxTotalBytes          int64
	MaxBufferedRecords     int
	MaxProtectedStateBytes int
	MaxLossLedgerBytes     int64
	MaxRecoveryIndexBytes  int
	MaxQuarantineBytes     int64
	MaxQuarantineFiles     int
	MaxTemporaryBytes      int64
}

func DefaultLocalJournalLimits() LocalJournalLimits {
	return LocalJournalLimits{
		MaxBlockRecords:        256,
		MaxBlockBytes:          MaxPayloadBytes,
		MaxSegmentBytes:        1 << 20,
		MaxSegments:            256,
		MaxTotalBytes:          64 << 20,
		MaxBufferedRecords:     1024,
		MaxProtectedStateBytes: 64 << 10,
		MaxLossLedgerBytes:     4 << 20,
		MaxRecoveryIndexBytes:  1 << 20,
		MaxQuarantineBytes:     4 << 20,
		MaxQuarantineFiles:     64,
		MaxTemporaryBytes:      1 << 20,
	}
}

type AllocatedIdentity struct {
	Sequence uint64
	ID       string
}

type ProtectedState struct {
	DeviceID               string
	NextSequence           uint64
	ActivePolicyRef        string
	ActiveConfigurationRef string
	Pending                []AllocatedIdentity
}

type LossRange struct {
	First uint64 `json:"first"`
	Last  uint64 `json:"last"`
}

type LostRecordIdentity struct {
	Sequence uint64 `json:"sequence"`
	ID       string `json:"record_id"`
}

type LossLedgerEntry struct {
	ID               string               `json:"id"`
	Epoch            uint64               `json:"epoch,omitempty"`
	Kind             string               `json:"kind"`
	Reason           string               `json:"reason"`
	Priority         RetentionPriority    `json:"priority,omitempty"`
	IncomingPriority RetentionPriority    `json:"incoming_priority,omitempty"`
	OperationID      string               `json:"operation_id,omitempty"`
	KnownLostRecords uint64               `json:"known_lost_records,omitempty"`
	Segment          string               `json:"segment,omitempty"`
	SegmentDigest    string               `json:"segment_digest,omitempty"`
	Offset           int64                `json:"offset,omitempty"`
	FrameBytes       int64                `json:"frame_bytes,omitempty"`
	BoundaryKnown    bool                 `json:"boundary_known,omitempty"`
	UnknownIdentity  bool                 `json:"unknown_identity,omitempty"`
	UnknownCount     bool                 `json:"unknown_count,omitempty"`
	Records          []LostRecordIdentity `json:"records,omitempty"`
	IncomingRecords  []LostRecordIdentity `json:"incoming_records,omitempty"`
	Ranges           []LossRange          `json:"sequence_ranges,omitempty"`
	Summary          *LossLedgerSummary   `json:"summary,omitempty"`
}

type AppendState string

const (
	AppendBuffered AppendState = "buffered"
	AppendWritten  AppendState = "written_not_confirmed"
	AppendDurable  AppendState = "durably_confirmed"
	AppendRejected AppendState = "rejected_and_accounted"
)

type LocalAppendResult struct {
	Record Record
	State  AppendState
}

type LocalJournalStats struct {
	RetainedRecords              uint64            `json:"retained_records"`
	BufferedRecords              int               `json:"buffered_records"`
	EvictedRecords               uint64            `json:"evicted_records"`
	RejectedRecords              uint64            `json:"rejected_records"`
	UnclassifiedLosses           uint64            `json:"unclassified_losses"`
	TelemetryBytes               int64             `json:"telemetry_bytes"`
	ProtectedStateBytes          int64             `json:"protected_state_bytes"`
	LossLedgerBytes              int64             `json:"loss_ledger_bytes"`
	LossSummaryBytes             int64             `json:"loss_summary_bytes"`
	AcknowledgementBytes         int64             `json:"acknowledgement_bytes"`
	AcknowledgementFiles         int               `json:"acknowledgement_files"`
	QuarantineBytes              int64             `json:"quarantine_bytes"`
	QuarantineFiles              int               `json:"quarantine_files"`
	TemporaryBytes               int64             `json:"temporary_bytes"`
	TotalBytes                   int64             `json:"total_bytes"`
	TransientLimitBytes          int64             `json:"transient_limit_bytes"`
	MaxObservedTransientBytes    int64             `json:"max_observed_transient_bytes"`
	SegmentCount                 int               `json:"segment_count"`
	ProtectedStateWriteOps       uint64            `json:"protected_state_write_ops"`
	ProtectedStateBytesWritten   uint64            `json:"protected_state_bytes_written"`
	ProtectedStateSyncOps        uint64            `json:"protected_state_sync_ops"`
	TelemetryWriteOps            uint64            `json:"telemetry_write_ops"`
	TelemetryBytesWritten        int64             `json:"telemetry_bytes_written"`
	TelemetrySyncOps             uint64            `json:"telemetry_sync_ops"`
	PayloadBytesWritten          int64             `json:"payload_bytes_written"`
	FrameBytesWritten            int64             `json:"frame_bytes_written"`
	CodecIDBytesWritten          int64             `json:"codec_id_bytes_written"`
	LossLedgerWriteOps           uint64            `json:"loss_ledger_write_ops"`
	LossLedgerBytesWritten       int64             `json:"loss_ledger_bytes_written"`
	LossLedgerSyncOps            uint64            `json:"loss_ledger_sync_ops"`
	LossSummaryWriteOps          uint64            `json:"loss_summary_write_ops"`
	LossSummaryBytesWritten      int64             `json:"loss_summary_bytes_written"`
	LossSummarySyncOps           uint64            `json:"loss_summary_sync_ops"`
	TotalApplicationWriteOps     uint64            `json:"total_application_write_ops"`
	TotalApplicationBytesWritten int64             `json:"total_application_bytes_written"`
	TotalApplicationSyncOps      uint64            `json:"total_application_sync_ops"`
	CompactedLossEntries         uint64            `json:"compacted_loss_entries"`
	CompactedIdentityReferences  uint64            `json:"compacted_identity_references"`
	CompactedKnownLostRecords    uint64            `json:"compacted_known_lost_records"`
	CompactedUnknownOutcomes     uint64            `json:"compacted_unknown_outcomes"`
	LossSummary                  LossLedgerSummary `json:"loss_summary"`
}

type LocalJournalEntry struct {
	Record   Record
	Priority RetentionPriority
}

type journalBuffer struct {
	metadata Metadata
	records  []Record
}

type LocalJournal struct {
	mu                   sync.Mutex
	syncMu               sync.Mutex
	dir                  string
	codec                Codec
	limits               LocalJournalLimits
	protected            *protectedStateStore
	ledger               *lossLedger
	summary              *lossSummaryStore
	stores               map[RetentionPriority]*BlockStore
	buffers              map[RetentionPriority]*journalBuffer
	failed               bool
	closed               bool
	maxTransientObserved int64

	faultHook func(string) error
}

func OpenLocalJournal(dir string, codec Codec, limits LocalJournalLimits) (*LocalJournal, error) {
	return openLocalJournalWithFaultHook(dir, codec, limits, nil)
}

func OpenLocalJournalForDevice(dir, deviceID string, codec Codec, limits LocalJournalLimits) (*LocalJournal, error) {
	if _, err := uuidBytes(deviceID); err != nil {
		return nil, fmt.Errorf("validate device identity: %w", err)
	}
	return openLocalJournalWithIdentityAndFaultHook(dir, deviceID, codec, limits, nil)
}

func openLocalJournalWithFaultHook(dir string, codec Codec, limits LocalJournalLimits, faultHook func(string) error) (*LocalJournal, error) {
	return openLocalJournalWithIdentityAndFaultHook(dir, "", codec, limits, faultHook)
}

func openLocalJournalWithIdentityAndFaultHook(
	dir, initialDeviceID string,
	codec Codec,
	limits LocalJournalLimits,
	faultHook func(string) error,
) (*LocalJournal, error) {
	if codec == nil || codec.Name() == "" || len(codec.Name()) > 255 {
		return nil, fmt.Errorf("a named storage codec is required")
	}
	if err := validateLocalJournalLimits(limits); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create local journal directory: %w", err)
	}
	protected, protectionFault, err := openProtectedState(
		dir, limits.MaxProtectedStateBytes, limits.MaxBufferedRecords, initialDeviceID,
	)
	if err != nil {
		return nil, err
	}
	summary, err := openLossSummary(dir)
	if err != nil {
		_ = protected.Close()
		return nil, err
	}
	ledger, interruptedLedger, staleLedger, err := openLossLedger(
		filepath.Join(dir, "loss-ledger.ctj"), limits.MaxLossLedgerBytes, summary.summary.Epoch,
	)
	if err != nil {
		_ = summary.Close()
		_ = protected.Close()
		return nil, err
	}
	journal := &LocalJournal{
		dir: dir, codec: codec, limits: limits, protected: protected, ledger: ledger, summary: summary,
		stores: make(map[RetentionPriority]*BlockStore, 4), buffers: make(map[RetentionPriority]*journalBuffer, 4),
		faultHook: faultHook,
	}
	protected.faultHook = journal.injectFault
	summary.faultHook = journal.injectFault
	fail := func(openErr error) (*LocalJournal, error) {
		for _, store := range journal.stores {
			_ = store.Close()
		}
		_ = journal.ledger.Close()
		_ = journal.summary.Close()
		_ = journal.protected.Close()
		return nil, openErr
	}
	if err := journal.summary.EnsureRedundant(); err != nil {
		return fail(fmt.Errorf("complete loss-summary redundancy: %w", err))
	}
	if staleLedger {
		if err := journal.ledger.TruncateForEpoch(journal.summary.summary.Epoch); err != nil {
			return fail(fmt.Errorf("complete interrupted loss-ledger compaction: %w", err))
		}
	}
	if err := journal.ledger.Scan(func(LossLedgerEntry) error { return nil }); err != nil {
		return fail(fmt.Errorf("validate persistent loss ledger: %w", err))
	}
	if protectionFault != "" {
		if err := journal.addLoss(LossLedgerEntry{
			Kind: "protected_state_recovery", Reason: protectionFault, UnknownIdentity: true,
		}); err != nil {
			return fail(fmt.Errorf("persist protected-state recovery report: %w", err))
		}
	}
	if interruptedLedger >= 0 {
		if err := journal.addLoss(LossLedgerEntry{
			Kind:   "loss_ledger_interruption",
			Reason: fmt.Sprintf("incomplete final ledger frame at byte %d was discarded; pending identity reconciliation follows", interruptedLedger),
		}); err != nil {
			return fail(fmt.Errorf("report interrupted loss-ledger update: %w", err))
		}
	}
	for _, priority := range allRetentionPriorities() {
		laneDir := filepath.Join(dir, "telemetry-"+priority.String())
		if err := os.MkdirAll(laneDir, 0o700); err != nil {
			return fail(fmt.Errorf("create %s journal lane: %w", priority, err))
		}
		if err := journal.quarantineInvalidSegmentNames(priority, laneDir); err != nil {
			return fail(err)
		}
		store, err := OpenBlockStoreRecover(laneDir, codec, BlockStoreLimits{
			MaxBlockRecords: limits.MaxBlockRecords,
			MaxBlockBytes:   limits.MaxBlockBytes,
			MaxSegmentBytes: limits.MaxSegmentBytes,
			MaxSegments:     limits.MaxSegments + 1,
			MaxStorageBytes: limits.MaxTotalBytes + limits.MaxSegmentBytes + limits.MaxLossLedgerBytes,
		}, func(fault SegmentFault) error {
			return journal.addLoss(LossLedgerEntry{
				Kind:            "corrupt_or_incomplete_frame",
				Reason:          fault.Reason,
				Priority:        priority,
				Segment:         filepath.Join(filepath.Base(laneDir), fault.Segment),
				Offset:          fault.Offset,
				FrameBytes:      fault.FrameBytes,
				BoundaryKnown:   fault.BoundaryKnown,
				UnknownIdentity: true,
				UnknownCount:    true,
			})
		})
		if err != nil {
			return fail(fmt.Errorf("open %s journal lane: %w", priority, err))
		}
		store.faultHook = journal.injectFault
		journal.stores[priority] = store
		journal.buffers[priority] = &journalBuffer{}
	}
	if err := journal.replayEvictionIntents(); err != nil {
		return fail(fmt.Errorf("recover interrupted retention operation: %w", err))
	}
	if err := journal.reconcileAllocationsAndGaps(); err != nil {
		return fail(fmt.Errorf("reconcile journal recovery state: %w", err))
	}
	if err := journal.recoverSyncAcknowledgements(); err != nil {
		return fail(fmt.Errorf("recover synchronization acknowledgements: %w", err))
	}
	if err := journal.enforceConfiguredCapacity(); err != nil {
		return fail(fmt.Errorf("enforce configured journal limits: %w", err))
	}
	for _, store := range journal.stores {
		if err := store.Sync(); err != nil {
			return fail(fmt.Errorf("synchronize recovered journal blocks: %w", err))
		}
	}
	stats, err := journal.statsLocked()
	if err != nil {
		return fail(err)
	}
	if stats.TotalBytes > stats.TransientLimitBytes {
		return fail(fmt.Errorf("recovered journal occupies %d bytes; transient ceiling is %d",
			stats.TotalBytes, stats.TransientLimitBytes))
	}
	if stats.QuarantineBytes > limits.MaxQuarantineBytes ||
		stats.QuarantineFiles > limits.MaxQuarantineFiles ||
		stats.TemporaryBytes > limits.MaxTemporaryBytes {
		return fail(fmt.Errorf("recovered quarantine or temporary storage exceeds configured limits"))
	}
	if stats.TotalBytes > journal.maxTransientObserved {
		journal.maxTransientObserved = stats.TotalBytes
	}
	return journal, nil
}

func validateLocalJournalLimits(limits LocalJournalLimits) error {
	if limits.MaxBlockRecords < 1 || limits.MaxBlockRecords > MaxBlockRecords ||
		limits.MaxBlockBytes < 1 || limits.MaxBlockBytes > MaxPayloadBytes ||
		limits.MaxSegmentBytes < segmentFrameHeaderBytes+2 ||
		limits.MaxSegmentBytes > MaxPayloadBytes*16 ||
		limits.MaxSegments < 1 || limits.MaxSegments > 4095 ||
		limits.MaxBufferedRecords < limits.MaxBlockRecords ||
		limits.MaxBufferedRecords > 8192 ||
		limits.MaxProtectedStateBytes < 1024 ||
		limits.MaxProtectedStateBytes > 1<<20 ||
		limits.MaxLossLedgerBytes < 1024 ||
		limits.MaxLossLedgerBytes > 64<<20 ||
		limits.MaxRecoveryIndexBytes < 1 || limits.MaxRecoveryIndexBytes > 64<<20 ||
		limits.MaxQuarantineBytes < 0 || limits.MaxQuarantineBytes > 1<<30 ||
		limits.MaxQuarantineFiles < 0 || limits.MaxQuarantineFiles > 4096 ||
		limits.MaxTemporaryBytes < 0 || limits.MaxTemporaryBytes > 1<<30 ||
		limits.MaxTotalBytes > 1<<50 ||
		limits.MaxTotalBytes < int64(limits.MaxProtectedStateBytes*2+2*lossSummarySlotSize)+
			limits.MaxLossLedgerBytes+segmentFrameHeaderBytes+2 {
		return fmt.Errorf("local journal limits are invalid or cannot contain protected state, loss summary, loss ledger and one frame")
	}
	return nil
}

func allRetentionPriorities() []RetentionPriority {
	return []RetentionPriority{
		RetentionP1Critical, RetentionP2Actuator, RetentionP3Routine, RetentionP4Debug,
	}
}

func (j *LocalJournal) DeviceID() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.protected.State().DeviceID
}

func (j *LocalJournal) ProtectedState() ProtectedState {
	j.mu.Lock()
	defer j.mu.Unlock()
	return cloneProtectedState(j.protected.State())
}

func (j *LocalJournal) UpdateProtectedReferences(policyRef, configurationRef string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return err
	}
	state := j.protected.State()
	state.ActivePolicyRef = policyRef
	state.ActiveConfigurationRef = configurationRef
	if err := j.protected.Update(state); err != nil {
		j.failed = true
		return fmt.Errorf("persist protected policy and configuration references: %w", err)
	}
	return nil
}

func (j *LocalJournal) Append(observation Observation, priority RetentionPriority) (LocalAppendResult, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return LocalAppendResult{}, err
	}
	if !priority.valid() {
		return LocalAppendResult{}, fmt.Errorf("unknown retention priority %d", priority)
	}
	if err := observation.Validate(); err != nil {
		return LocalAppendResult{}, err
	}
	buffer := j.buffers[priority]
	metadata := metadataFor(j.protected.State().DeviceID, observation)
	if len(buffer.records) > 0 && buffer.metadata != metadata {
		if _, err := j.flushPriority(priority); err != nil {
			return LocalAppendResult{}, fmt.Errorf("flush block before metadata transition: %w", err)
		}
	}
	if len(j.protected.State().Pending) >= j.limits.MaxBufferedRecords ||
		len(buffer.records) >= j.limits.MaxBlockRecords {
		if err := j.flushPendingBeforeAppend(); err != nil {
			return LocalAppendResult{}, fmt.Errorf("flush bounded allocation buffer: %w", err)
		}
		buffer = j.buffers[priority]
	}
	state := j.protected.State()
	if state.NextSequence == 0 || state.NextSequence == math.MaxUint64 {
		return LocalAppendResult{}, fmt.Errorf("persistent sequence space is exhausted")
	}
	id, err := newUUIDv4()
	if err != nil {
		return LocalAppendResult{}, err
	}
	record := Record{ID: id, Sequence: state.NextSequence, Observation: cloneObservation(observation)}
	candidate := append(append([]Record(nil), buffer.records...), record)
	candidateMetadata := metadata
	if len(buffer.records) > 0 {
		candidateMetadata = buffer.metadata
	}
	_, encodeErr := j.codec.EncodeBlock(candidateMetadata, candidate)
	if encodeErr != nil && len(buffer.records) > 0 {
		if _, err := j.flushPriority(priority); err != nil {
			return LocalAppendResult{}, fmt.Errorf("flush block before codec limit: %w", err)
		}
		buffer = j.buffers[priority]
		candidate = []Record{record}
		candidateMetadata = metadata
		_, encodeErr = j.codec.EncodeBlock(candidateMetadata, candidate)
	}
	next := cloneProtectedState(state)
	next.NextSequence++
	next.Pending = append(next.Pending, AllocatedIdentity{Sequence: record.Sequence, ID: record.ID})
	if err := j.protected.Update(next); err != nil {
		j.failed = true
		return LocalAppendResult{}, fmt.Errorf("persist allocated device sequence and identity: %w", err)
	}
	if encodeErr != nil {
		buffer.metadata = candidateMetadata
		buffer.records = []Record{record}
		if err := j.rejectBuffered(priority, "record exceeds codec or block resource limits"); err != nil {
			j.failed = true
			return LocalAppendResult{Record: record}, fmt.Errorf("record encoding rejected but loss accounting failed: %w", err)
		}
		return LocalAppendResult{Record: record, State: AppendRejected}, fmt.Errorf("record cannot fit a supported codec block: %w", encodeErr)
	}
	if len(buffer.records) == 0 {
		buffer.metadata = metadata
	}
	buffer.records = append(buffer.records, record)
	payload, err := j.codec.EncodeBlock(buffer.metadata, buffer.records)
	if err != nil || len(payload) > j.limits.MaxBlockBytes {
		if len(buffer.records) == 1 {
			if err == nil {
				err = fmt.Errorf("block exceeds configured byte limit")
			}
			if lossErr := j.rejectBuffered(priority, "record exceeds configured block byte limit"); lossErr != nil {
				j.failed = true
				return LocalAppendResult{Record: record}, errors.Join(err, lossErr)
			}
			return LocalAppendResult{Record: record, State: AppendRejected}, err
		}
		last := buffer.records[len(buffer.records)-1]
		buffer.records = buffer.records[:len(buffer.records)-1]
		if _, flushErr := j.flushPriority(priority); flushErr != nil {
			buffer.records = append(buffer.records, last)
			j.failed = true
			return LocalAppendResult{Record: record}, fmt.Errorf("flush previous block after byte limit: %w", flushErr)
		}
		buffer.metadata = metadata
		buffer.records = []Record{record}
	}
	if len(buffer.records) >= j.limits.MaxBlockRecords {
		if _, err := j.flushPriority(priority); err != nil {
			state := AppendWritten
			if len(buffer.records) == 0 {
				state = AppendRejected
			}
			return LocalAppendResult{Record: record, State: state}, err
		}
		return LocalAppendResult{Record: record, State: AppendDurable}, nil
	}
	return LocalAppendResult{Record: record, State: AppendBuffered}, nil
}

func (j *LocalJournal) flushPendingBeforeAppend() error {
	for attempt := 0; attempt <= len(allRetentionPriorities()); attempt++ {
		if _, err := j.flushAll(); err != nil {
			if j.failed || !strings.Contains(err.Error(), "capacity exceeded") {
				return err
			}
			pending := false
			for _, buffer := range j.buffers {
				if len(buffer.records) > 0 {
					pending = true
					break
				}
			}
			if !pending {
				return nil
			}
			if attempt == len(allRetentionPriorities()) {
				return err
			}
			continue
		}
		return nil
	}
	return fmt.Errorf("bounded allocation buffer could not be flushed")
}

func cloneObservation(observation Observation) Observation {
	if observation.Value != nil {
		value := *observation.Value
		observation.Value = &value
	}
	return observation
}

func cloneProtectedState(state ProtectedState) ProtectedState {
	state.Pending = append([]AllocatedIdentity(nil), state.Pending...)
	return state
}

func (j *LocalJournal) Flush() ([]Record, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return nil, err
	}
	return j.flushAll()
}

func (j *LocalJournal) flushAll() ([]Record, error) {
	var durable []Record
	for _, priority := range allRetentionPriorities() {
		flushed, err := j.flushPriority(priority)
		durable = append(durable, flushed...)
		if err != nil {
			return durable, err
		}
	}
	return durable, nil
}

func (j *LocalJournal) flushPriority(priority RetentionPriority) ([]Record, error) {
	buffer := j.buffers[priority]
	if len(buffer.records) == 0 {
		return nil, nil
	}
	payload, err := j.codec.EncodeBlock(buffer.metadata, buffer.records)
	if err != nil {
		if rejectErr := j.rejectBuffered(priority, "block encoding failed: "+err.Error()); rejectErr != nil {
			return nil, errors.Join(err, rejectErr)
		}
		return nil, fmt.Errorf("encode buffered block: %w", err)
	}
	frameBytes := int64(segmentFrameHeaderBytes + 1 + len(j.codec.Name()) + len(payload))
	if len(payload) > j.limits.MaxBlockBytes || frameBytes > j.limits.MaxSegmentBytes {
		if rejectErr := j.rejectBuffered(priority, "block exceeds configured physical limits"); rejectErr != nil {
			return nil, errors.Join(fmt.Errorf("block exceeds configured physical limits"), rejectErr)
		}
		return nil, fmt.Errorf("block exceeds configured physical limits")
	}
	plans, err := j.makeCapacity(priority, frameBytes)
	if err != nil {
		if rejectErr := j.rejectBuffered(priority, "capacity retention could not preserve higher or equal priorities"); rejectErr != nil {
			j.failed = true
			return nil, errors.Join(err, rejectErr)
		}
		return nil, err
	}
	transientBytes := frameBytes
	for _, plan := range plans {
		intentBytes, err := encodedLossEntryBytes(plan.intent)
		if err != nil {
			return nil, err
		}
		completion, err := j.makeLossEntry(LossLedgerEntry{
			Kind: "capacity_eviction_complete", OperationID: plan.intent.ID,
			Reason:   "durable incoming block confirmed before eligible segment reclamation",
			Priority: plan.priority, KnownLostRecords: uint64(len(plan.intent.Records)),
		})
		if err != nil {
			return nil, err
		}
		completionBytes, err := encodedLossEntryBytes(completion)
		if err != nil {
			return nil, err
		}
		transientBytes += intentBytes + completionBytes
	}
	if err := j.ensureTransientCapacity(transientBytes); err != nil {
		if rejectErr := j.rejectBuffered(priority, "transient storage budget cannot safely complete retention"); rejectErr != nil {
			j.failed = true
			return nil, errors.Join(err, rejectErr)
		}
		return nil, err
	}
	store := j.stores[priority]
	if err := store.AppendBlock(buffer.metadata, buffer.records); err != nil {
		j.failed = true
		return nil, fmt.Errorf("write %s block: %w", priority, err)
	}
	if err := j.observeTransientUsage(); err != nil {
		j.failed = true
		return nil, fmt.Errorf("account transient storage after block write: %w", err)
	}
	if err := j.injectFault("after-block-write-before-sync"); err != nil {
		j.failed = true
		return nil, err
	}
	if err := store.Sync(); err != nil {
		j.failed = true
		return nil, fmt.Errorf("synchronize %s block: %w", priority, err)
	}
	if err := j.injectFault("after-block-sync-before-protected-state"); err != nil {
		j.failed = true
		return nil, err
	}
	state := j.protected.State()
	committed := make(map[string]bool, len(buffer.records))
	for _, record := range buffer.records {
		committed[record.ID] = true
	}
	pending := state.Pending[:0]
	for _, allocated := range state.Pending {
		if !committed[allocated.ID] {
			pending = append(pending, allocated)
		}
	}
	state.Pending = pending
	if err := j.protected.Update(state); err != nil {
		j.failed = true
		return nil, fmt.Errorf("persist synchronized block allocation completion: %w", err)
	}
	for _, plan := range plans {
		if err := j.addLoss(plan.intent); err != nil {
			j.failed = true
			return nil, fmt.Errorf("persist eviction intent for %s: %w", plan.intent.Segment, err)
		}
		if err := j.injectFault("after-eviction-intent-before-remove"); err != nil {
			j.failed = true
			return nil, err
		}
		if err := j.stores[plan.priority].RemoveSegment(plan.path); err != nil {
			j.failed = true
			return nil, fmt.Errorf("complete %s retention eviction: %w", plan.priority, err)
		}
		if err := j.injectFault("after-eviction-remove-before-complete"); err != nil {
			j.failed = true
			return nil, err
		}
		if err := j.addLoss(LossLedgerEntry{
			Kind: "capacity_eviction_complete", OperationID: plan.intent.ID,
			Reason:   "durable incoming block confirmed before eligible segment reclamation",
			Priority: plan.priority, KnownLostRecords: uint64(len(plan.intent.Records)),
		}); err != nil {
			j.failed = true
			return nil, fmt.Errorf("persist completed retention eviction: %w", err)
		}
	}
	flushed := make([]Record, len(buffer.records))
	for i, record := range buffer.records {
		flushed[i] = cloneRecord(record)
	}
	buffer.records = nil
	buffer.metadata = Metadata{}
	return flushed, nil
}

func (j *LocalJournal) rejectBuffered(priority RetentionPriority, reason string) error {
	buffer := j.buffers[priority]
	if len(buffer.records) == 0 {
		return nil
	}
	entry := LossLedgerEntry{
		Kind: "rejected_incoming", Reason: reason, Priority: priority,
		Records: recordIdentities(buffer.records),
	}
	if err := j.addLoss(entry); err != nil {
		j.failed = true
		return err
	}
	if err := j.injectFault("after-rejection-loss-before-protected-state"); err != nil {
		j.failed = true
		return err
	}
	rejected := make(map[string]bool, len(buffer.records))
	for _, record := range buffer.records {
		rejected[record.ID] = true
	}
	state := j.protected.State()
	pending := state.Pending[:0]
	for _, allocated := range state.Pending {
		if !rejected[allocated.ID] {
			pending = append(pending, allocated)
		}
	}
	state.Pending = pending
	if err := j.protected.Update(state); err != nil {
		j.failed = true
		return fmt.Errorf("persist rejected allocation cleanup: %w", err)
	}
	buffer.records = nil
	buffer.metadata = Metadata{}
	return nil
}

func (j *LocalJournal) makeCapacity(priority RetentionPriority, frameBytes int64) ([]evictionPlan, error) {
	store := j.stores[priority]
	rotate, err := store.NeedsRotation(frameBytes)
	if err != nil {
		return nil, err
	}
	stats, err := j.statsLocked()
	if err != nil {
		return nil, err
	}
	total := stats.TotalBytes + frameBytes
	segments := stats.SegmentCount
	if rotate {
		segments++
	}
	if total <= j.steadyCapacity(stats.LossLedgerBytes) && segments <= j.limits.MaxSegments {
		return nil, nil
	}
	var plans []evictionPlan
	var projectedBytes int64
	var projectedSegments int
	var projectedLedger int64
	for attempt := 0; attempt < 2; attempt++ {
		plans, projectedBytes, projectedSegments, projectedLedger, err = j.planEvictions(
			priority, frameBytes, rotate, stats, j.buffers[priority].records,
		)
		if err != nil {
			return nil, err
		}
		if projectedLedger <= j.limits.MaxLossLedgerBytes {
			break
		}
		if attempt == 1 {
			return nil, fmt.Errorf("capacity exceeded and required retention evidence cannot fit the loss ledger")
		}
		if err := j.compactLossLedger(); err != nil {
			return nil, fmt.Errorf("compact loss history before retention planning: %w", err)
		}
		stats, err = j.statsLocked()
		if err != nil {
			return nil, err
		}
	}
	if projectedBytes > j.steadyCapacity(projectedLedger) || projectedSegments > j.limits.MaxSegments {
		return nil, fmt.Errorf("capacity exceeded and no eligible lower-priority segment can be safely reclaimed")
	}
	return plans, nil
}

func (j *LocalJournal) steadyCapacity(ledgerBytes int64) int64 {
	return j.limits.MaxTotalBytes - j.limits.MaxLossLedgerBytes + ledgerBytes
}

type evictionPlan struct {
	priority RetentionPriority
	path     string
	intent   LossLedgerEntry
	size     int64
}

func (j *LocalJournal) planEvictions(priority RetentionPriority, frameBytes int64, rotate bool, stats LocalJournalStats, incoming []Record) ([]evictionPlan, int64, int, int64, error) {
	projectedBytes := stats.TotalBytes + frameBytes
	projectedSegments := stats.SegmentCount
	if rotate {
		projectedSegments++
	}
	projectedLedger := stats.LossLedgerBytes
	plans := make([]evictionPlan, 0)
	for candidate := RetentionP4Debug; candidate > priority; candidate-- {
		store := j.stores[candidate]
		for _, path := range store.SegmentPaths() {
			records, size, err := store.SegmentRecords(path)
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			if len(records) == 0 {
				return nil, projectedBytes, projectedSegments, projectedLedger,
					fmt.Errorf("cannot safely evict a segment with no verified record identities")
			}
			digest, err := digestFile(path, j.limits.MaxSegmentBytes)
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			intent, err := j.makeLossEntry(LossLedgerEntry{
				Kind:             "capacity_eviction_intent",
				Reason:           "eligible segment is reclaimed only after the incoming block is synchronized",
				Priority:         candidate,
				IncomingPriority: priority,
				Segment:          filepath.Join("telemetry-"+candidate.String(), filepath.Base(path)),
				SegmentDigest:    digest,
				Records:          recordIdentities(records),
				IncomingRecords:  recordIdentities(incoming),
			})
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			completion, err := j.makeLossEntry(LossLedgerEntry{
				Kind: "capacity_eviction_complete", OperationID: intent.ID,
				Reason:   "durable incoming block confirmed before eligible segment reclamation",
				Priority: candidate, KnownLostRecords: uint64(len(records)),
			})
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			intentBytes, err := encodedLossEntryBytes(intent)
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			completionBytes, err := encodedLossEntryBytes(completion)
			if err != nil {
				return nil, projectedBytes, projectedSegments, projectedLedger, err
			}
			plans = append(plans, evictionPlan{priority: candidate, path: path, intent: intent, size: size})
			projectedBytes += intentBytes + completionBytes - size
			projectedLedger += intentBytes + completionBytes
			projectedSegments--
			if projectedBytes <= j.steadyCapacity(projectedLedger) && projectedSegments <= j.limits.MaxSegments &&
				projectedLedger <= j.limits.MaxLossLedgerBytes {
				return plans, projectedBytes, projectedSegments, projectedLedger, nil
			}
		}
	}
	return plans, projectedBytes, projectedSegments, projectedLedger, nil
}

func recordIdentities(records []Record) []LostRecordIdentity {
	identities := make([]LostRecordIdentity, len(records))
	for i, record := range records {
		identities[i] = LostRecordIdentity{Sequence: record.Sequence, ID: record.ID}
	}
	return identities
}

func encodedLossEntryBytes(entry LossLedgerEntry) (int64, error) {
	entry.ID = ""
	payload, err := json.Marshal(entry)
	if err != nil {
		return 0, err
	}
	digest := sha256.Sum256(payload)
	entry.ID = hex.EncodeToString(digest[:])
	payload, err = json.Marshal(entry)
	if err != nil {
		return 0, err
	}
	if len(payload) > MaxPayloadBytes {
		return 0, fmt.Errorf("loss event exceeds maximum frame payload")
	}
	return int64(segmentFrameHeaderBytes + len(payload)), nil
}

func digestFile(path string, limit int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", fmt.Errorf("segment exceeds configured digest bound")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (j *LocalJournal) Scan(visit func(LocalJournalEntry) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return err
	}
	if visit == nil {
		return fmt.Errorf("journal scan visitor is required")
	}
	for _, priority := range allRetentionPriorities() {
		err := j.stores[priority].ScanRecover(func(block Block) error {
			if block.Metadata.DeviceID != j.protected.State().DeviceID {
				return fmt.Errorf("block device identity differs from protected identity")
			}
			for _, record := range block.Records {
				if err := visit(LocalJournalEntry{Record: cloneRecord(record), Priority: priority}); err != nil {
					return err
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
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (j *LocalJournal) LossEvents(visit func(LossLedgerEntry) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.checkOpen(); err != nil {
		return err
	}
	summary := j.summary.Snapshot()
	if summary.CompactedEntries > 0 {
		if err := visit(LossLedgerEntry{
			ID: "historical-summary", Kind: "historical_loss_summary",
			Reason:           "older detail was compacted; aggregate counts are exact, while listed sequence ranges may be bounded",
			KnownLostRecords: summary.KnownLostRecords, UnknownCount: summary.UnknownOutcomeEvents > 0,
			UnknownIdentity: summary.CompactedIdentityReferences > 0,
			Ranges:          append([]LossRange(nil), summary.SequenceRanges...),
			Summary:         &summary,
		}); err != nil {
			return err
		}
	}
	return j.ledger.Scan(visit)
}

func (j *LocalJournal) Stats() (LocalJournalStats, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.statsLocked()
}

func (j *LocalJournal) statsLocked() (LocalJournalStats, error) {
	protectedBytes, err := j.protected.StoredBytes()
	if err != nil {
		return LocalJournalStats{}, fmt.Errorf("stat protected state for resource accounting: %w", err)
	}
	ledgerBytes, err := j.ledger.StoredBytes()
	if err != nil {
		return LocalJournalStats{}, fmt.Errorf("stat loss ledger for resource accounting: %w", err)
	}
	summaryBytes, err := j.summary.StoredBytes()
	if err != nil {
		return LocalJournalStats{}, fmt.Errorf("stat loss summary for resource accounting: %w", err)
	}
	summary := j.summary.Snapshot()
	stats := LocalJournalStats{
		BufferedRecords:             len(j.protected.State().Pending),
		ProtectedStateBytes:         protectedBytes,
		LossLedgerBytes:             ledgerBytes,
		LossSummaryBytes:            summaryBytes,
		CompactedLossEntries:        summary.CompactedEntries,
		CompactedIdentityReferences: summary.CompactedIdentityReferences,
		CompactedKnownLostRecords:   summary.KnownLostRecords,
		CompactedUnknownOutcomes:    summary.UnknownOutcomeEvents,
		LossSummary:                 summary,
		MaxObservedTransientBytes:   j.maxTransientObserved,
		ProtectedStateWriteOps:      j.protected.writeOps,
		ProtectedStateBytesWritten:  j.protected.bytesWritten,
		ProtectedStateSyncOps:       j.protected.syncOps,
		LossLedgerWriteOps:          j.ledger.writeOps,
		LossLedgerBytesWritten:      j.ledger.bytesWritten,
		LossLedgerSyncOps:           j.ledger.syncOps,
		LossSummaryWriteOps:         j.summary.writeOps,
		LossSummaryBytesWritten:     j.summary.bytesWritten,
		LossSummarySyncOps:          j.summary.syncOps,
	}
	for _, store := range j.stores {
		storeStats := store.Stats()
		writeStats := store.ApplicationWriteStats()
		stats.RetainedRecords += storeStats.Observations
		stats.TelemetryWriteOps += writeStats.WriteOps
		stats.TelemetryBytesWritten += writeStats.BytesWritten
		stats.TelemetrySyncOps += writeStats.SyncOps
		stats.PayloadBytesWritten += writeStats.PayloadBytesWritten
		stats.FrameBytesWritten += writeStats.FrameBytesWritten
		stats.CodecIDBytesWritten += writeStats.CodecIDBytesWritten
	}
	stats.TotalApplicationWriteOps = stats.ProtectedStateWriteOps + stats.TelemetryWriteOps +
		stats.LossLedgerWriteOps + stats.LossSummaryWriteOps
	stats.TotalApplicationBytesWritten = int64(stats.ProtectedStateBytesWritten) +
		stats.TelemetryBytesWritten + stats.LossLedgerBytesWritten + stats.LossSummaryBytesWritten
	stats.TotalApplicationSyncOps = stats.ProtectedStateSyncOps + stats.TelemetrySyncOps +
		stats.LossLedgerSyncOps + stats.LossSummarySyncOps
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return stats, fmt.Errorf("read journal directory for resource accounting: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			if entry.Name() == syncAcknowledgementDirectory {
				ackPath := filepath.Join(j.dir, entry.Name())
				files, err := os.ReadDir(ackPath)
				if err != nil {
					return stats, fmt.Errorf("read acknowledgement inventory: %w", err)
				}
				for _, file := range files {
					info, err := file.Info()
					if err != nil {
						return stats, err
					}
					if !info.Mode().IsRegular() {
						return stats, fmt.Errorf("acknowledgement directory contains a non-regular file %q", filepath.Join(ackPath, file.Name()))
					}
					if strings.HasSuffix(file.Name(), ".tmp") {
						stats.TemporaryBytes += info.Size()
					} else {
						stats.AcknowledgementBytes += info.Size()
						stats.AcknowledgementFiles++
					}
				}
				continue
			}
			if !strings.HasPrefix(entry.Name(), "telemetry-") {
				continue
			}
			lanePath := filepath.Join(j.dir, entry.Name())
			files, err := os.ReadDir(lanePath)
			if err != nil {
				return stats, fmt.Errorf("read journal lane inventory: %w", err)
			}
			for _, file := range files {
				info, err := file.Info()
				if err != nil {
					return stats, err
				}
				if !info.Mode().IsRegular() {
					return stats, fmt.Errorf("journal lane contains a non-regular file %q", filepath.Join(lanePath, file.Name()))
				}
				switch {
				case strings.HasPrefix(file.Name(), "quarantine-"):
					stats.QuarantineBytes += info.Size()
					stats.QuarantineFiles++
				case strings.HasPrefix(file.Name(), "block-segment-"):
					stats.TelemetryBytes += info.Size()
					stats.SegmentCount++
				default:
					stats.TemporaryBytes += info.Size()
				}
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return stats, err
		}
		if !info.Mode().IsRegular() {
			return stats, fmt.Errorf("journal root contains a non-regular entry %q", filepath.Join(j.dir, entry.Name()))
		}
		switch entry.Name() {
		case "protected-state.bin", "loss-ledger.ctj", "loss-summary.bin":
		default:
			stats.TemporaryBytes += info.Size()
		}
	}
	stats.TotalBytes = stats.TelemetryBytes + stats.ProtectedStateBytes + stats.LossLedgerBytes +
		stats.LossSummaryBytes + stats.AcknowledgementBytes + stats.QuarantineBytes + stats.TemporaryBytes
	stats.TransientLimitBytes = j.limits.MaxTotalBytes + j.limits.MaxSegmentBytes + j.limits.MaxLossLedgerBytes
	stats.EvictedRecords = sumLossCounts(summary, lossCategoryEvicted)
	stats.RejectedRecords = sumLossCounts(summary, lossCategoryRejected)
	stats.UnclassifiedLosses = summary.UnknownOutcomeEvents
	err = j.ledger.Scan(func(entry LossLedgerEntry) error {
		switch entry.Kind {
		case "capacity_eviction_complete":
			stats.EvictedRecords += entry.KnownLostRecords
		case "rejected_incoming":
			stats.RejectedRecords += uint64(len(entry.Records))
		}
		if entry.UnknownCount {
			stats.UnclassifiedLosses++
		}
		return nil
	})
	if err != nil {
		return stats, fmt.Errorf("summarize persistent loss ledger: %w", err)
	}
	return stats, nil
}

func (j *LocalJournal) observeTransientUsage() error {
	stats, err := j.statsLocked()
	if err != nil {
		return err
	}
	if stats.TotalBytes > j.maxTransientObserved {
		j.maxTransientObserved = stats.TotalBytes
	}
	return nil
}

func (j *LocalJournal) makeLossEntry(entry LossLedgerEntry) (LossLedgerEntry, error) {
	entry.Epoch = j.ledger.epoch
	id, err := lossEntryID(entry)
	if err != nil {
		return entry, err
	}
	entry.ID = id
	return entry, nil
}

func (j *LocalJournal) addLoss(entry LossLedgerEntry) error {
	complete, err := j.makeLossEntry(entry)
	if err != nil {
		return fmt.Errorf("encode loss ledger entry: %w", err)
	}
	exists, err := j.ledger.contains(complete.ID)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	frameBytes, err := encodedLossEntryBytes(complete)
	if err != nil {
		return err
	}
	ledgerBytes, err := j.ledger.StoredBytes()
	if err != nil {
		return err
	}
	if frameBytes > j.limits.MaxLossLedgerBytes-ledgerBytes {
		if entry.Kind == "capacity_eviction_intent" || entry.Kind == "capacity_eviction_complete" {
			return fmt.Errorf("persistent loss ledger is full while retention state must remain detailed")
		}
		if err := j.compactLossLedger(); err != nil {
			j.failed = true
			return fmt.Errorf("compact persistent loss history before append: %w", err)
		}
		complete, err = j.makeLossEntry(entry)
		if err != nil {
			return err
		}
		frameBytes, err = encodedLossEntryBytes(complete)
		if err != nil {
			return err
		}
		ledgerBytes, err = j.ledger.StoredBytes()
		if err != nil {
			return err
		}
		if frameBytes > j.limits.MaxLossLedgerBytes-ledgerBytes {
			return fmt.Errorf("loss event exceeds the available ledger capacity after compaction")
		}
	}
	if err := j.ensureTransientCapacity(frameBytes); err != nil {
		if entry.Kind == "capacity_eviction_intent" || entry.Kind == "capacity_eviction_complete" {
			return err
		}
		if err := j.compactLossLedger(); err != nil {
			j.failed = true
			return fmt.Errorf("compact loss history before transient-budget append: %w", err)
		}
		complete, err = j.makeLossEntry(entry)
		if err != nil {
			return err
		}
		frameBytes, err = encodedLossEntryBytes(complete)
		if err != nil {
			return err
		}
		if err := j.ensureTransientCapacity(frameBytes); err != nil {
			return err
		}
	}
	if err := j.ledger.Append(complete, j.injectFault); err != nil {
		j.failed = true
		return err
	}
	return j.observeTransientUsage()
}

func (j *LocalJournal) ensureTransientCapacity(additional int64) error {
	if additional < 0 {
		return fmt.Errorf("transient storage reservation cannot be negative")
	}
	stats, err := j.statsLocked()
	if err != nil {
		return err
	}
	if additional > stats.TransientLimitBytes || stats.TotalBytes > stats.TransientLimitBytes-additional {
		return fmt.Errorf("operation requires %d transient bytes with %d of %d already in use",
			additional, stats.TotalBytes, stats.TransientLimitBytes)
	}
	return nil
}

func sumLossCounts(summary LossLedgerSummary, category lossCategory) uint64 {
	var total uint64
	for priority := range summary.KnownLostByCategoryPriority[category] {
		total += summary.KnownLostByCategoryPriority[category][priority]
	}
	return total
}

func (j *LocalJournal) compactLossLedger() error {
	summary := j.summary.Snapshot()
	unresolved := make(map[string]bool)
	entries := uint64(0)
	if err := j.ledger.Scan(func(entry LossLedgerEntry) error {
		entries++
		switch entry.Kind {
		case "capacity_eviction_intent":
			unresolved[entry.ID] = true
		case "capacity_eviction_complete", "capacity_eviction_cancelled":
			delete(unresolved, entry.OperationID)
		}
		aggregateLossEntry(&summary, entry)
		return nil
	}); err != nil {
		return err
	}
	if entries == 0 {
		return nil
	}
	for _, pending := range unresolved {
		if pending {
			return fmt.Errorf("cannot compact loss history while retention intents are unresolved")
		}
	}
	if summary.Epoch == math.MaxUint64 || summary.Compactions == math.MaxUint64 {
		return fmt.Errorf("loss-summary epoch is exhausted")
	}
	summary.Epoch++
	summary.Compactions++
	if err := j.injectFault("before-loss-summary-commit"); err != nil {
		return err
	}
	if err := j.summary.Commit(summary, func() error {
		return j.injectFault("after-loss-summary-first-slot")
	}); err != nil {
		return fmt.Errorf("persist compacted loss summary: %w", err)
	}
	if err := j.injectFault("after-loss-summary-commit"); err != nil {
		return err
	}
	if err := j.injectFault("before-loss-ledger-truncate"); err != nil {
		return err
	}
	if err := j.ledger.TruncateForEpoch(summary.Epoch); err != nil {
		return err
	}
	return j.injectFault("after-loss-ledger-truncate")
}

func (j *LocalJournal) replayEvictionIntents() error {
	intents := make([]LossLedgerEntry, 0)
	if err := j.ledger.Scan(func(entry LossLedgerEntry) error {
		if entry.Kind != "capacity_eviction_intent" || entry.Segment == "" {
			return nil
		}
		intents = append(intents, entry)
		return nil
	}); err != nil {
		return err
	}
	for _, entry := range intents {
		terminal, err := j.ledger.ScanForOperation(entry.ID)
		if err != nil {
			return err
		}
		if terminal {
			continue
		}
		priority := entry.Priority
		if !priority.valid() {
			return fmt.Errorf("eviction intent has invalid priority")
		}
		path := filepath.Join(j.dir, entry.Segment)
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				if err := j.addLoss(LossLedgerEntry{
					Kind: "capacity_eviction_complete", OperationID: entry.ID,
					Reason:   "target segment was already removed after its durable intent",
					Priority: priority, KnownLostRecords: uint64(len(entry.Records)),
				}); err != nil {
					return err
				}
				continue
			}
			return err
		}
		records, _, err := j.stores[priority].SegmentRecords(path)
		if err != nil {
			return err
		}
		recordSet := make(map[string]bool, len(entry.Records))
		for _, identity := range entry.Records {
			recordSet[identity.ID] = true
		}
		matches := false
		for _, record := range records {
			if recordSet[record.ID] {
				matches = true
				break
			}
		}
		if !matches {
			digest, err := digestFile(path, j.limits.MaxSegmentBytes)
			if err != nil {
				return err
			}
			matches = digest == entry.SegmentDigest
		}
		incomingPresent, err := j.recordsPresent(entry.IncomingPriority, entry.IncomingRecords)
		if err != nil {
			return err
		}
		if !matches {
			if incomingPresent || len(entry.IncomingRecords) == 0 {
				if err := j.addLoss(LossLedgerEntry{
					Kind: "capacity_eviction_complete", OperationID: entry.ID,
					Reason:   "intended source segment is no longer present",
					Priority: priority, KnownLostRecords: uint64(len(entry.Records)),
				}); err != nil {
					return err
				}
				continue
			}
			if err := j.addLoss(LossLedgerEntry{
				Kind: "capacity_eviction_cancelled", OperationID: entry.ID,
				Reason:   "source segment changed and incoming block was not durably stored",
				Priority: priority,
			}); err != nil {
				return err
			}
			continue
		}
		if !incomingPresent && len(entry.IncomingRecords) != 0 {
			if err := j.addLoss(LossLedgerEntry{
				Kind: "capacity_eviction_cancelled", OperationID: entry.ID,
				Reason:   "incoming block was not durably stored; retained source segment preserved",
				Priority: priority,
			}); err != nil {
				return err
			}
			continue
		}
		if err := j.stores[priority].RemoveSegment(path); err != nil {
			return err
		}
		if err := j.addLoss(LossLedgerEntry{
			Kind: "capacity_eviction_complete", OperationID: entry.ID,
			Reason:   "recovered durable incoming block before source segment reclamation",
			Priority: priority, KnownLostRecords: uint64(len(entry.Records)),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (j *LocalJournal) recordsPresent(priority RetentionPriority, identities []LostRecordIdentity) (bool, error) {
	if len(identities) == 0 {
		return true, nil
	}
	if !priority.valid() {
		return false, fmt.Errorf("eviction intent has invalid incoming priority")
	}
	pending := make(map[string]uint64, len(identities))
	for _, identity := range identities {
		pending[identity.ID] = identity.Sequence
	}
	err := j.stores[priority].ScanRecover(func(block Block) error {
		for _, record := range block.Records {
			if sequence, ok := pending[record.ID]; ok && sequence == record.Sequence {
				delete(pending, record.ID)
			}
		}
		return nil
	}, nil)
	return len(pending) == 0, err
}

func (j *LocalJournal) quarantineInvalidSegmentNames(priority RetentionPriority, laneDir string) error {
	entries, err := os.ReadDir(laneDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "block-segment-") {
			continue
		}
		if _, err := parseBlockSegmentIndex(entry.Name()); err == nil {
			continue
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("invalid segment entry %q cannot be quarantined safely", entry.Name())
		}
		path := filepath.Join(laneDir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("inspect malformed segment before quarantine: %w", err)
		}
		stats, err := j.statsLocked()
		if err != nil {
			return err
		}
		if stats.QuarantineFiles >= j.limits.MaxQuarantineFiles ||
			info.Size() > j.limits.MaxQuarantineBytes-stats.QuarantineBytes {
			return fmt.Errorf("quarantine storage limit would be exceeded by %q", entry.Name())
		}
		digest, err := digestFile(path, j.limits.MaxSegmentBytes)
		if err != nil {
			return fmt.Errorf("inspect malformed segment name: %w", err)
		}
		if err := j.addLoss(LossLedgerEntry{
			Kind: "unrecoverable_segment_name", Reason: "segment filename is malformed; content quarantined",
			Priority: priority, Segment: filepath.Join("telemetry-"+priority.String(), entry.Name()),
			SegmentDigest: digest, UnknownIdentity: true, UnknownCount: true,
		}); err != nil {
			return fmt.Errorf("persist malformed segment loss: %w", err)
		}
		quarantine := filepath.Join(laneDir, "quarantine-"+entry.Name())
		if err := os.Rename(path, quarantine); err != nil {
			return fmt.Errorf("quarantine malformed segment: %w", err)
		}
		if err := syncDirectory(laneDir); err != nil {
			return fmt.Errorf("synchronize malformed segment quarantine: %w", err)
		}
	}
	return nil
}

func (j *LocalJournal) reconcileAllocationsAndGaps() error {
	state := j.protected.State()
	pending := make(map[string]AllocatedIdentity, len(state.Pending))
	for _, allocation := range state.Pending {
		pending[allocation.ID] = allocation
	}
	var maximum uint64
	for _, priority := range allRetentionPriorities() {
		if err := j.stores[priority].ScanRecover(func(block Block) error {
			if block.Metadata.DeviceID != state.DeviceID {
				return fmt.Errorf("block metadata refers to another device")
			}
			for _, record := range block.Records {
				if err := record.Validate(); err != nil {
					return fmt.Errorf("invalid retained record at sequence %d: %w", record.Sequence, err)
				}
				if record.Sequence > maximum {
					maximum = record.Sequence
				}
				if allocated, ok := pending[record.ID]; ok {
					if allocated.Sequence != record.Sequence {
						return fmt.Errorf("retained record identity has conflicting sequence")
					}
					delete(pending, record.ID)
				}
			}
			return nil
		}, nil); err != nil {
			return err
		}
	}
	if err := j.ledger.Scan(func(entry LossLedgerEntry) error {
		for _, identity := range append(append([]LostRecordIdentity(nil), entry.Records...), entry.IncomingRecords...) {
			if identity.Sequence == 0 {
				return fmt.Errorf("loss ledger contains a zero sequence")
			}
			if identity.Sequence > maximum {
				maximum = identity.Sequence
			}
			if allocated, ok := pending[identity.ID]; ok {
				if allocated.Sequence != identity.Sequence {
					return fmt.Errorf("loss identity has conflicting sequence")
				}
				delete(pending, identity.ID)
			}
		}
		for _, sequenceRange := range entry.Ranges {
			if sequenceRange.First == 0 || sequenceRange.Last < sequenceRange.First {
				return fmt.Errorf("loss ledger contains an invalid sequence range")
			}
			if sequenceRange.Last > maximum {
				maximum = sequenceRange.Last
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("validate loss evidence and reconcile protected allocations: %w", err)
	}
	if maximum == math.MaxUint64 {
		return fmt.Errorf("retained sequence exhausts identity space")
	}
	if maximum >= state.NextSequence {
		state.NextSequence = maximum + 1
	}
	if len(pending) > 0 {
		allocations := make([]AllocatedIdentity, 0, len(pending))
		for _, allocation := range pending {
			allocations = append(allocations, allocation)
		}
		sort.Slice(allocations, func(i, k int) bool { return allocations[i].Sequence < allocations[k].Sequence })
		if err := j.addLoss(LossLedgerEntry{
			Kind:    "interrupted_buffered_allocation",
			Reason:  "allocated observation was not found in any recovered durable block",
			Records: identitiesToLossRecords(allocations),
		}); err != nil {
			return fmt.Errorf("account interrupted buffered identities: %w", err)
		}
	}
	state.Pending = nil
	if err := j.protected.Update(state); err != nil {
		return fmt.Errorf("persist recovered protected sequence and allocation state: %w", err)
	}
	return nil
}

func identitiesToLossRecords(identities []AllocatedIdentity) []LostRecordIdentity {
	out := make([]LostRecordIdentity, len(identities))
	for i, identity := range identities {
		out[i] = LostRecordIdentity{Sequence: identity.Sequence, ID: identity.ID}
	}
	return out
}

func (j *LocalJournal) enforceConfiguredCapacity() error {
	for {
		stats, err := j.statsLocked()
		if err != nil {
			return err
		}
		if stats.TotalBytes <= j.steadyCapacity(stats.LossLedgerBytes) &&
			stats.SegmentCount <= j.limits.MaxSegments {
			return nil
		}
		var removed bool
		for priorityValue := int(RetentionP4Debug); priorityValue >= int(RetentionP1Critical); priorityValue-- {
			priority := RetentionPriority(priorityValue)
			paths := j.stores[priority].SegmentPaths()
			if len(paths) == 0 {
				continue
			}
			records, size, err := j.stores[priority].SegmentRecords(paths[0])
			if err != nil {
				return err
			}
			if len(records) == 0 {
				return fmt.Errorf("cannot reclaim segment without verified identities during capacity recovery")
			}
			ledgerBytes, err := j.ledger.StoredBytes()
			if err != nil {
				return err
			}
			if ledgerBytes > 0 {
				if err := j.compactLossLedger(); err != nil {
					return fmt.Errorf("compact loss history before capacity recovery: %w", err)
				}
			}
			digest, err := digestFile(paths[0], j.limits.MaxSegmentBytes)
			if err != nil {
				return err
			}
			intent, err := j.makeLossEntry(LossLedgerEntry{
				Kind:          "capacity_eviction_intent",
				Reason:        "configured capacity reduction: lowest priority first, oldest segment within priority",
				Priority:      priority,
				Segment:       filepath.Join("telemetry-"+priority.String(), filepath.Base(paths[0])),
				SegmentDigest: digest, Records: recordIdentities(records),
			})
			if err != nil {
				return err
			}
			if err := j.addLoss(intent); err != nil {
				return err
			}
			if err := j.stores[priority].RemoveSegment(paths[0]); err != nil {
				return err
			}
			if err := j.addLoss(LossLedgerEntry{
				Kind: "capacity_eviction_complete", OperationID: intent.ID,
				Reason:   "configured capacity reduction reclaimed the lowest-priority segment",
				Priority: priority, KnownLostRecords: uint64(len(records)),
			}); err != nil {
				return err
			}
			_ = size
			removed = true
			break
		}
		if !removed {
			return fmt.Errorf("configured storage limits cannot be met without evicting protected or ineligible state")
		}
	}
}

func (j *LocalJournal) injectFault(point string) error {
	if j.faultHook != nil {
		return j.faultHook(point)
	}
	return nil
}

func (j *LocalJournal) checkOpen() error {
	if j.closed {
		return fmt.Errorf("local journal is closed")
	}
	if j.failed {
		return fmt.Errorf("local journal requires restart recovery after a failed operation")
	}
	return nil
}

func (j *LocalJournal) Close() error {
	j.syncMu.Lock()
	defer j.syncMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return fmt.Errorf("local journal is already closed")
	}
	var closeErrors []error
	if !j.failed {
		if _, err := j.flushAll(); err != nil {
			closeErrors = append(closeErrors, fmt.Errorf("flush local journal on close: %w", err))
		}
	}
	for _, store := range j.stores {
		if err := store.Close(); err != nil {
			closeErrors = append(closeErrors, err)
		}
	}
	if err := j.ledger.Close(); err != nil {
		closeErrors = append(closeErrors, err)
	}
	if err := j.summary.Close(); err != nil {
		closeErrors = append(closeErrors, err)
	}
	if err := j.protected.Close(); err != nil {
		closeErrors = append(closeErrors, err)
	}
	j.closed = true
	return errors.Join(closeErrors...)
}

const (
	protectedStateMagic    = "JPS1"
	protectedStateHeader   = 42
	protectedStateChecksum = 4
)

type protectedStateStore struct {
	file         *os.File
	writerAt     io.WriterAt
	slotSize     int
	slot         int
	generation   uint64
	state        ProtectedState
	maxPending   int
	writeOps     uint64
	bytesWritten uint64
	syncOps      uint64
	faultHook    func(string) error
}

func openProtectedState(dir string, slotSize, maxPending int, initialDeviceID string) (*protectedStateStore, string, error) {
	path := filepath.Join(dir, "protected-state.bin")
	_, statErr := os.Stat(path)
	created := os.IsNotExist(statErr)
	if statErr != nil && !created {
		return nil, "", fmt.Errorf("inspect protected-state path: %w", statErr)
	}
	if created {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, "", fmt.Errorf("inspect journal directory before protected-state initialization: %w", err)
		}
		for _, entry := range entries {
			if entry.Name() == "loss-ledger.ctj" || entry.Name() == "loss-summary.bin" ||
				entry.Name() == syncAcknowledgementDirectory ||
				(strings.HasPrefix(entry.Name(), "telemetry-") && entry.IsDir()) {
				return nil, "", fmt.Errorf("protected state is missing from a non-empty journal directory; refusing to regenerate device identity")
			}
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("open protected state: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, "", err
	}
	store := &protectedStateStore{file: file, writerAt: file, slotSize: slotSize, maxPending: maxPending}
	if info.Size() == 0 {
		if !created {
			_ = file.Close()
			return nil, "", fmt.Errorf("existing protected-state file is empty; refusing to regenerate device identity")
		}
		if err := file.Truncate(int64(slotSize * 2)); err != nil {
			_ = file.Close()
			return nil, "", fmt.Errorf("allocate protected state slots: %w", err)
		}
		deviceID := initialDeviceID
		if deviceID == "" {
			deviceID, err = newUUIDv4()
			if err != nil {
				_ = file.Close()
				return nil, "", err
			}
		}
		store.state = ProtectedState{DeviceID: deviceID, NextSequence: 1}
		store.generation = 1
		store.slot = 0
		if err := store.writeSlot(0, store.generation, store.state); err != nil {
			_ = file.Close()
			return nil, "", fmt.Errorf("initialize protected state: %w", err)
		}
		if err := syncDirectory(dir); err != nil {
			_ = file.Close()
			return nil, "", fmt.Errorf("synchronize protected-state directory entry: %w", err)
		}
		return store, "", nil
	}
	if info.Size() != int64(slotSize*2) {
		_ = file.Close()
		return nil, "", fmt.Errorf("protected state file has invalid size %d", info.Size())
	}
	type decodedSlot struct {
		state      ProtectedState
		generation uint64
		valid      bool
		blank      bool
		raw        []byte
	}
	slots := [2]decodedSlot{}
	for index := range slots {
		raw := make([]byte, slotSize)
		n, readErr := file.ReadAt(raw, int64(index*slotSize))
		slots[index].raw = raw[:n]
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			_ = file.Close()
			return nil, "", fmt.Errorf("read protected state slot: %w", readErr)
		}
		state, generation, blank, decodeErr := decodeProtectedSlot(raw)
		slots[index].blank = blank
		if decodeErr == nil && !blank {
			slots[index].state, slots[index].generation, slots[index].valid = state, generation, true
		}
	}
	chosen := -1
	for i := range slots {
		if slots[i].valid && (chosen < 0 || slots[i].generation > slots[chosen].generation) {
			chosen = i
		}
	}
	if slots[0].valid && slots[1].valid {
		lower, upper := slots[0].generation, slots[1].generation
		if lower > upper {
			lower, upper = upper, lower
		}
		if upper-lower != 1 {
			_ = file.Close()
			return nil, "", fmt.Errorf("protected-state slots have a nonconsecutive generation gap")
		}
	}
	if chosen < 0 {
		_ = file.Close()
		return nil, "", fmt.Errorf("both persistent protected-state slots are invalid")
	}
	store.state, store.generation, store.slot = slots[chosen].state, slots[chosen].generation, chosen
	if initialDeviceID != "" && store.state.DeviceID != initialDeviceID {
		_ = file.Close()
		return nil, "", fmt.Errorf("protected journal identity does not match the registered device")
	}
	if (store.generation-1)%2 != uint64(chosen) {
		_ = file.Close()
		return nil, "", fmt.Errorf("protected state generation and slot parity disagree")
	}
	for i := range slots {
		if !slots[i].valid {
			continue
		}
		if slots[i].state.DeviceID != store.state.DeviceID {
			_ = file.Close()
			return nil, "", fmt.Errorf("protected-state slots contain conflicting device identities")
		}
		if (slots[i].generation-1)%2 != uint64(i) {
			_ = file.Close()
			return nil, "", fmt.Errorf("protected-state slot generation parity is invalid")
		}
	}
	fault := ""
	other := 1 - chosen
	if !slots[other].valid && !slots[other].blank {
		fault = "one protected-state slot was torn or corrupted; newest valid identity slot retained"
		sequence, generation, deviceID, ok := protectedSlotHighWater(slots[other].raw)
		if !ok {
			_ = file.Close()
			return nil, "", fmt.Errorf("invalid protected-state slot does not preserve a readable sequence boundary; refusing fallback")
		}
		if deviceID != store.state.DeviceID {
			_ = file.Close()
			return nil, "", fmt.Errorf("invalid protected-state slot contains a conflicting device identity")
		}
		if generation >= store.generation ||
			store.generation-generation != 1 ||
			(generation-1)%2 != uint64(other) {
			_ = file.Close()
			return nil, "", fmt.Errorf("invalid protected-state slot has an inconsistent generation; refusing fallback")
		}
		if sequence > store.state.NextSequence {
			_ = file.Close()
			return nil, "", fmt.Errorf("invalid protected-state slot has a newer sequence boundary that cannot be authenticated; refusing fallback")
		}
	}
	return store, fault, nil
}

func protectedSlotHighWater(raw []byte) (uint64, uint64, string, bool) {
	if len(raw) < protectedStateHeader || string(raw[:4]) != protectedStateMagic {
		return 0, 0, "", false
	}
	generation := binary.LittleEndian.Uint64(raw[4:12])
	sequence := binary.LittleEndian.Uint64(raw[12:20])
	var device [16]byte
	copy(device[:], raw[20:36])
	deviceID := formatUUID(device)
	if generation == 0 || sequence == 0 {
		return 0, 0, "", false
	}
	if _, err := uuidBytes(deviceID); err != nil {
		return 0, 0, "", false
	}
	return sequence, generation, deviceID, true
}

func decodeProtectedSlot(raw []byte) (ProtectedState, uint64, bool, error) {
	if len(raw) == 0 || allZero(raw) {
		return ProtectedState{}, 0, true, nil
	}
	if len(raw) < protectedStateHeader+protectedStateChecksum || string(raw[:4]) != protectedStateMagic {
		return ProtectedState{}, 0, false, fmt.Errorf("invalid protected-state header")
	}
	generation := binary.LittleEndian.Uint64(raw[4:12])
	next := binary.LittleEndian.Uint64(raw[12:20])
	var device [16]byte
	copy(device[:], raw[20:36])
	policyLength := int(binary.LittleEndian.Uint16(raw[36:38]))
	configLength := int(binary.LittleEndian.Uint16(raw[38:40]))
	pendingCount := int(binary.LittleEndian.Uint16(raw[40:42]))
	payloadEnd := protectedStateHeader + pendingCount*24 + policyLength + configLength
	if generation == 0 || next == 0 || payloadEnd+protectedStateChecksum > len(raw) {
		return ProtectedState{}, generation, false, fmt.Errorf("invalid protected-state lengths or counters")
	}
	expected := binary.LittleEndian.Uint32(raw[payloadEnd : payloadEnd+protectedStateChecksum])
	if crc32.ChecksumIEEE(raw[:payloadEnd]) != expected {
		return ProtectedState{}, generation, false, fmt.Errorf("protected-state checksum mismatch")
	}
	state := ProtectedState{DeviceID: formatUUID(device), NextSequence: next}
	if _, err := uuidBytes(state.DeviceID); err != nil {
		return ProtectedState{}, generation, false, fmt.Errorf("invalid protected device identity: %w", err)
	}
	cursor := protectedStateHeader
	state.Pending = make([]AllocatedIdentity, pendingCount)
	seen := make(map[string]bool, pendingCount)
	seenSequences := make(map[uint64]bool, pendingCount)
	for i := range state.Pending {
		sequence := binary.LittleEndian.Uint64(raw[cursor : cursor+8])
		var id [16]byte
		copy(id[:], raw[cursor+8:cursor+24])
		cursor += 24
		state.Pending[i] = AllocatedIdentity{Sequence: sequence, ID: formatUUID(id)}
		if sequence == 0 || sequence >= next || seen[state.Pending[i].ID] || seenSequences[sequence] {
			return ProtectedState{}, generation, false, fmt.Errorf("invalid or duplicate pending identity")
		}
		if _, err := uuidBytes(state.Pending[i].ID); err != nil {
			return ProtectedState{}, generation, false, err
		}
		seen[state.Pending[i].ID] = true
		seenSequences[sequence] = true
	}
	state.ActivePolicyRef = string(raw[cursor : cursor+policyLength])
	cursor += policyLength
	state.ActiveConfigurationRef = string(raw[cursor : cursor+configLength])
	if !utf8.ValidString(state.ActivePolicyRef) || !utf8.ValidString(state.ActiveConfigurationRef) {
		return ProtectedState{}, generation, false, fmt.Errorf("protected references are not valid UTF-8")
	}
	return state, generation, false, nil
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

func (s *protectedStateStore) encode(state ProtectedState, generation uint64) ([]byte, error) {
	device, err := uuidBytes(state.DeviceID)
	if err != nil || state.NextSequence == 0 {
		return nil, fmt.Errorf("invalid protected identity or sequence state")
	}
	if len(state.Pending) > s.maxPending || len(state.Pending) > math.MaxUint16 ||
		len(state.ActivePolicyRef) > math.MaxUint16 || len(state.ActiveConfigurationRef) > math.MaxUint16 {
		return nil, fmt.Errorf("protected state exceeds configured metadata limits")
	}
	if !utf8.ValidString(state.ActivePolicyRef) || !utf8.ValidString(state.ActiveConfigurationRef) {
		return nil, fmt.Errorf("protected references must be valid UTF-8")
	}
	size := protectedStateHeader + len(state.Pending)*24 +
		len(state.ActivePolicyRef) + len(state.ActiveConfigurationRef) + protectedStateChecksum
	if size > s.slotSize {
		return nil, fmt.Errorf("protected state requires %d bytes; slot limit is %d", size, s.slotSize)
	}
	data := make([]byte, size)
	copy(data[:4], protectedStateMagic)
	binary.LittleEndian.PutUint64(data[4:12], generation)
	binary.LittleEndian.PutUint64(data[12:20], state.NextSequence)
	copy(data[20:36], device[:])
	binary.LittleEndian.PutUint16(data[36:38], uint16(len(state.ActivePolicyRef)))
	binary.LittleEndian.PutUint16(data[38:40], uint16(len(state.ActiveConfigurationRef)))
	binary.LittleEndian.PutUint16(data[40:42], uint16(len(state.Pending)))
	cursor := protectedStateHeader
	seenIDs := make(map[string]bool, len(state.Pending))
	seenSequences := make(map[uint64]bool, len(state.Pending))
	for _, allocation := range state.Pending {
		id, err := uuidBytes(allocation.ID)
		if err != nil || allocation.Sequence == 0 || allocation.Sequence >= state.NextSequence ||
			seenIDs[allocation.ID] || seenSequences[allocation.Sequence] {
			return nil, fmt.Errorf("invalid pending allocation in protected state")
		}
		seenIDs[allocation.ID] = true
		seenSequences[allocation.Sequence] = true
		binary.LittleEndian.PutUint64(data[cursor:cursor+8], allocation.Sequence)
		copy(data[cursor+8:cursor+24], id[:])
		cursor += 24
	}
	copy(data[cursor:], state.ActivePolicyRef)
	cursor += len(state.ActivePolicyRef)
	copy(data[cursor:], state.ActiveConfigurationRef)
	cursor += len(state.ActiveConfigurationRef)
	binary.LittleEndian.PutUint32(data[cursor:cursor+4], crc32.ChecksumIEEE(data[:cursor]))
	return data, nil
}

func (s *protectedStateStore) writeSlot(slot int, generation uint64, state ProtectedState) error {
	data, err := s.encode(state, generation)
	if err != nil {
		return err
	}
	if s.faultHook != nil {
		if err := s.faultHook("before-protected-state-write"); err != nil {
			return err
		}
	}
	bytesWritten, writeOps, err := writeAtFullCount(s.writerAt, data, int64(slot*s.slotSize))
	s.bytesWritten += uint64(bytesWritten)
	s.writeOps += writeOps
	if err != nil {
		return err
	}
	if s.faultHook != nil {
		if err := s.faultHook("after-protected-state-write-before-sync"); err != nil {
			return err
		}
		if err := s.faultHook("before-protected-state-sync"); err != nil {
			return err
		}
	}
	s.syncOps++
	if err := s.file.Sync(); err != nil {
		return err
	}
	if s.faultHook != nil {
		if err := s.faultHook("after-protected-state-sync"); err != nil {
			return err
		}
	}
	return nil
}

func writeAtFull(file io.WriterAt, data []byte, offset int64) error {
	_, _, err := writeAtFullCount(file, data, offset)
	return err
}

func writeAtFullCount(file io.WriterAt, data []byte, offset int64) (int64, uint64, error) {
	var bytesWritten int64
	var writeOps uint64
	for len(data) > 0 {
		n, err := file.WriteAt(data, offset)
		writeOps++
		if n > 0 {
			bytesWritten += int64(n)
			data = data[n:]
			offset += int64(n)
		}
		if err != nil {
			return bytesWritten, writeOps, err
		}
		if n == 0 {
			return bytesWritten, writeOps, io.ErrShortWrite
		}
	}
	return bytesWritten, writeOps, nil
}

func (s *protectedStateStore) State() ProtectedState {
	return cloneProtectedState(s.state)
}

func (s *protectedStateStore) Update(state ProtectedState) error {
	if s.generation == math.MaxUint64 {
		return fmt.Errorf("protected state generation is exhausted")
	}
	slot := 1 - s.slot
	generation := s.generation + 1
	if err := s.writeSlot(slot, generation, state); err != nil {
		return err
	}
	s.slot, s.generation, s.state = slot, generation, cloneProtectedState(state)
	return nil
}

func (s *protectedStateStore) StoredBytes() (int64, error) {
	info, err := s.file.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (s *protectedStateStore) Close() error {
	return s.file.Close()
}

type lossLedger struct {
	file         *os.File
	path         string
	maximum      int64
	epoch        uint64
	writeOps     uint64
	bytesWritten int64
	syncOps      uint64
}

func openLossLedger(path string, maximum int64, epoch uint64) (*lossLedger, int64, bool, error) {
	_, statErr := os.Stat(path)
	created := os.IsNotExist(statErr)
	if statErr != nil && !created {
		return nil, -1, false, fmt.Errorf("inspect loss ledger path: %w", statErr)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, -1, false, fmt.Errorf("open persistent loss ledger: %w", err)
	}
	ledger := &lossLedger{file: file, path: path, maximum: maximum, epoch: epoch}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, -1, false, err
	}
	offset := int64(0)
	sawStaleEpoch := false
	sawCurrentEpoch := false
	for offset < info.Size() {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			_ = file.Close()
			return nil, -1, false, err
		}
		payload, frameBytes, readErr := readSegmentFrameForRecovery(file)
		if readErr != nil {
			var fault segmentFrameFault
			if errors.As(readErr, &fault) && errors.Is(readErr, errIncompleteSegmentFrame) {
				if sawStaleEpoch && sawCurrentEpoch {
					_ = file.Close()
					return nil, -1, false, fmt.Errorf("loss ledger contains mixed epochs across compaction boundary")
				}
				if err := file.Truncate(offset); err != nil {
					_ = file.Close()
					return nil, -1, false, fmt.Errorf("truncate incomplete loss ledger tail: %w", err)
				}
				if err := file.Sync(); err != nil {
					_ = file.Close()
					return nil, -1, false, fmt.Errorf("synchronize loss ledger truncation: %w", err)
				}
				if offset > maximum {
					_ = file.Close()
					return nil, -1, false, fmt.Errorf("truncated loss ledger size %d exceeds configured bound %d", offset, maximum)
				}
				return ledger, offset, sawStaleEpoch, nil
			}
			_ = file.Close()
			return nil, -1, false, fmt.Errorf("loss ledger corruption at byte %d: %w", offset, readErr)
		}
		var entry LossLedgerEntry
		if err := json.Unmarshal(payload, &entry); err != nil {
			_ = file.Close()
			return nil, -1, false, fmt.Errorf("decode persistent loss entry at byte %d: %w", offset, err)
		}
		if entry.Epoch < epoch {
			sawStaleEpoch = true
		} else if entry.Epoch == epoch {
			sawCurrentEpoch = true
		} else {
			_ = file.Close()
			return nil, -1, false, fmt.Errorf("loss ledger epoch %d is ahead of summary epoch %d", entry.Epoch, epoch)
		}
		offset += frameBytes
	}
	if sawStaleEpoch && sawCurrentEpoch {
		_ = file.Close()
		return nil, -1, false, fmt.Errorf("loss ledger contains mixed epochs across compaction boundary")
	}
	if info.Size() > maximum {
		_ = file.Close()
		return nil, -1, false, fmt.Errorf("loss ledger size %d exceeds configured bound %d", info.Size(), maximum)
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil {
		_ = file.Close()
		return nil, -1, false, err
	}
	if created {
		if err := file.Sync(); err != nil {
			_ = file.Close()
			return nil, -1, false, fmt.Errorf("synchronize new loss ledger: %w", err)
		}
		if err := syncDirectory(filepath.Dir(path)); err != nil {
			_ = file.Close()
			return nil, -1, false, fmt.Errorf("synchronize loss-ledger directory entry: %w", err)
		}
	}
	return ledger, -1, sawStaleEpoch, nil
}

func (l *lossLedger) Scan(visit func(LossLedgerEntry) error) error {
	if visit == nil {
		return fmt.Errorf("loss ledger visitor is required")
	}
	file, err := os.Open(l.path)
	if err != nil {
		return err
	}
	defer file.Close()
	for {
		payload, err := readSegmentFrame(file)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read persistent loss entry: %w", err)
		}
		var entry LossLedgerEntry
		if err := json.Unmarshal(payload, &entry); err != nil {
			return fmt.Errorf("decode persistent loss entry: %w", err)
		}
		if entry.Epoch != l.epoch {
			return fmt.Errorf("persistent loss entry has unexpected epoch %d; expected %d", entry.Epoch, l.epoch)
		}
		if entry.ID == "" {
			return fmt.Errorf("persistent loss entry has no idempotency key")
		}
		expectedID, err := lossEntryID(entry)
		if err != nil {
			return fmt.Errorf("validate persistent loss entry identity: %w", err)
		}
		if entry.ID != expectedID || !validLossEntry(entry) {
			return fmt.Errorf("persistent loss entry identity or required fields are invalid")
		}
		if err := visit(entry); err != nil {
			return err
		}
	}
}

func (l *lossLedger) contains(id string) (bool, error) {
	found := false
	err := l.Scan(func(entry LossLedgerEntry) error {
		if entry.ID == id {
			found = true
		}
		return nil
	})
	return found, err
}

func (l *lossLedger) ScanForOperation(operationID string) (bool, error) {
	found := false
	err := l.Scan(func(entry LossLedgerEntry) error {
		if entry.OperationID == operationID &&
			(entry.Kind == "capacity_eviction_complete" || entry.Kind == "capacity_eviction_cancelled") {
			found = true
		}
		return nil
	})
	return found, err
}

func (l *lossLedger) Append(entry LossLedgerEntry, fault func(string) error) error {
	if !validLossEntry(entry) {
		return fmt.Errorf("loss ledger entry is missing required fields")
	}
	if entry.Epoch != l.epoch {
		return fmt.Errorf("loss ledger entry has unexpected epoch %d; expected %d", entry.Epoch, l.epoch)
	}
	expectedID, err := lossEntryID(entry)
	if err != nil {
		return err
	}
	if entry.ID != expectedID {
		return fmt.Errorf("loss ledger entry id does not match its contents")
	}
	exists, err := l.contains(entry.ID)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if len(payload) > MaxPayloadBytes {
		return fmt.Errorf("loss entry exceeds frame limit")
	}
	info, err := l.file.Stat()
	if err != nil {
		return err
	}
	frameBytes := int64(segmentFrameHeaderBytes + len(payload))
	if frameBytes > l.maximum-info.Size() {
		return fmt.Errorf("persistent loss ledger capacity exceeded")
	}
	if _, err := l.file.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	if fault != nil {
		if err := fault("before-loss-ledger-write"); err != nil {
			return err
		}
	}
	writtenBytes, writeOps, err := writeSegmentFrameCountAfterHeader(l.file, payload, func() error {
		if fault != nil {
			return fault("after-loss-ledger-frame-header")
		}
		return nil
	})
	l.bytesWritten += writtenBytes
	l.writeOps += writeOps
	if err != nil {
		return fmt.Errorf("append persistent loss entry: %w", err)
	}
	if fault != nil {
		if err := fault("after-loss-ledger-write-before-sync"); err != nil {
			return err
		}
		if err := fault("before-loss-ledger-sync"); err != nil {
			return err
		}
	}
	l.syncOps++
	if err := l.file.Sync(); err != nil {
		return fmt.Errorf("synchronize persistent loss entry: %w", err)
	}
	if fault != nil {
		if err := fault("after-loss-ledger-sync"); err != nil {
			return err
		}
	}
	return nil
}

func (l *lossLedger) TruncateForEpoch(epoch uint64) error {
	if epoch < l.epoch {
		return fmt.Errorf("loss ledger cannot move to an older epoch")
	}
	if err := l.file.Truncate(0); err != nil {
		return fmt.Errorf("truncate compacted loss ledger: %w", err)
	}
	l.syncOps++
	if err := l.file.Sync(); err != nil {
		return fmt.Errorf("synchronize compacted loss ledger: %w", err)
	}
	if _, err := l.file.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	l.epoch = epoch
	return nil
}

func (l *lossLedger) StoredBytes() (int64, error) {
	info, err := l.file.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (l *lossLedger) Close() error {
	return l.file.Close()
}

func validLossEntry(entry LossLedgerEntry) bool {
	return entry.ID != "" && entry.Kind != "" && entry.Reason != ""
}

func lossEntryID(entry LossLedgerEntry) (string, error) {
	entry.ID = ""
	payload, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}
