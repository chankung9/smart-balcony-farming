package telemetry

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const journalFrameOverhead = 8
const journalSegmentPrefix = "segment-"

type Priority uint8

const (
	PriorityLow Priority = iota
	PriorityNormal
	PriorityHigh
)

type JournalEntry struct {
	Record   Record   `json:"record"`
	Priority Priority `json:"priority"`
	Path     string   `json:"-"`
	Bytes    int64    `json:"-"`
}

type LossEvent struct {
	Sequence uint64 `json:"sequence,omitempty"`
	RecordID string `json:"record_id,omitempty"`
	Reason   string `json:"reason"`
}

type RecoveryReport struct {
	Recovered  uint64      `json:"recovered"`
	Corrupted  uint64      `json:"corrupted"`
	Incomplete uint64      `json:"incomplete"`
	Evicted    uint64      `json:"evicted"`
	Losses     []LossEvent `json:"loss_events"`
}

type journalState struct {
	DeviceID     string `json:"device_id"`
	NextSequence uint64 `json:"next_sequence"`
}

type journalDiskEntry struct {
	Record   Record   `json:"record"`
	Priority Priority `json:"priority"`
}

type Journal struct {
	mu       sync.Mutex
	dir      string
	capacity int64
	state    journalState
	entries  []JournalEntry
	used     int64
	recovery RecoveryReport
}

func OpenJournal(dir string, capacity int64) (*Journal, error) {
	if capacity < 1 {
		return nil, fmt.Errorf("journal capacity must be positive")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create journal directory: %w", err)
	}
	j := &Journal{dir: dir, capacity: capacity}
	statePath := filepath.Join(dir, "node-state.json")
	stateData, err := os.ReadFile(statePath)
	if err == nil {
		if err := json.Unmarshal(stateData, &j.state); err != nil {
			return nil, fmt.Errorf("decode persistent node state: %w", err)
		}
		if j.state.DeviceID == "" || j.state.NextSequence == 0 {
			return nil, fmt.Errorf("persistent node state is invalid")
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read persistent node state: %w", err)
	} else {
		deviceID, err := newUUIDv4()
		if err != nil {
			return nil, err
		}
		j.state = journalState{DeviceID: deviceID, NextSequence: 1}
		if err := j.persistState(); err != nil {
			return nil, err
		}
	}
	if err := j.recover(); err != nil {
		return nil, err
	}
	return j, nil
}

func (j *Journal) DeviceID() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state.DeviceID
}

func (j *Journal) Recovery() RecoveryReport {
	j.mu.Lock()
	defer j.mu.Unlock()
	report := j.recovery
	report.Losses = append([]LossEvent(nil), j.recovery.Losses...)
	return report
}

func (j *Journal) Enqueue(observation Observation, priority Priority) (Record, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if priority > PriorityHigh {
		return Record{}, fmt.Errorf("unknown retention priority %d", priority)
	}
	if err := observation.Validate(); err != nil {
		return Record{}, err
	}
	if observation.Value != nil {
		value := *observation.Value
		observation.Value = &value
	}
	id, err := newUUIDv4()
	if err != nil {
		return Record{}, err
	}
	record := Record{ID: id, Sequence: j.state.NextSequence, Observation: observation}
	j.state.NextSequence++
	if err := j.persistState(); err != nil {
		return Record{}, fmt.Errorf("persist allocated sequence before enqueue: %w", err)
	}
	payload, err := json.Marshal(journalDiskEntry{Record: record, Priority: priority})
	if err != nil {
		return Record{}, fmt.Errorf("encode journal entry: %w", err)
	}
	size := int64(len(payload) + journalFrameOverhead)
	if size > j.capacity {
		loss := LossEvent{Sequence: record.Sequence, RecordID: record.ID, Reason: "entry exceeds journal capacity"}
		j.recovery.Losses = append(j.recovery.Losses, loss)
		j.recovery.Evicted++
		return record, fmt.Errorf("journal entry exceeds capacity; identity %s sequence %d was not retained", record.ID, record.Sequence)
	}
	path := filepath.Join(j.dir, segmentName(record.Sequence))
	if err := writeJournalFrame(path, payload); err != nil {
		j.recovery.Losses = append(j.recovery.Losses, LossEvent{
			Sequence: record.Sequence, RecordID: record.ID, Reason: "durable journal write failed: " + err.Error(),
		})
		return record, fmt.Errorf("durably append sequence %d: %w", record.Sequence, err)
	}
	entry := JournalEntry{Record: record, Priority: priority, Path: path, Bytes: size}
	j.entries = append(j.entries, entry)
	j.used += size
	for j.used > j.capacity {
		victimIndex := j.lowestPriorityEntry()
		victim := j.entries[victimIndex]
		if err := os.Remove(victim.Path); err != nil {
			return record, fmt.Errorf("evict sequence %d to enforce capacity: %w", victim.Record.Sequence, err)
		}
		j.entries = append(j.entries[:victimIndex], j.entries[victimIndex+1:]...)
		j.used -= victim.Bytes
		j.recovery.Evicted++
		j.recovery.Losses = append(j.recovery.Losses, LossEvent{
			Sequence: victim.Record.Sequence, RecordID: victim.Record.ID, Reason: "capacity retention: lower priority, then oldest",
		})
	}
	return record, nil
}

func (j *Journal) Pending() []JournalEntry {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]JournalEntry, len(j.entries))
	for i, entry := range j.entries {
		out[i] = entry
		out[i].Record = cloneRecord(entry.Record)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Record.Sequence < out[b].Record.Sequence })
	return out
}

func cloneRecord(record Record) Record {
	if record.Observation.Value != nil {
		value := *record.Observation.Value
		record.Observation.Value = &value
	}
	return record
}

func (j *Journal) Acknowledge(sequence uint64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	index := -1
	for i := range j.entries {
		if j.entries[i].Record.Sequence == sequence {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("sequence %d is not pending", sequence)
	}
	entry := j.entries[index]
	marker := filepath.Join(j.dir, fmt.Sprintf("ack-%020d", sequence))
	if err := writeSyncedFile(marker, []byte("acknowledged\n")); err != nil {
		return fmt.Errorf("persist acknowledgement for sequence %d: %w", sequence, err)
	}
	if err := os.Remove(entry.Path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove acknowledged sequence %d: %w", sequence, err)
	}
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("finish acknowledged cleanup for sequence %d: %w", sequence, err)
	}
	j.entries = append(j.entries[:index], j.entries[index+1:]...)
	j.used -= entry.Bytes
	return nil
}

func (j *Journal) UsedBytes() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.used
}

func (j *Journal) lowestPriorityEntry() int {
	victim := 0
	for i := 1; i < len(j.entries); i++ {
		if j.entries[i].Priority < j.entries[victim].Priority ||
			(j.entries[i].Priority == j.entries[victim].Priority &&
				j.entries[i].Record.Sequence < j.entries[victim].Record.Sequence) {
			victim = i
		}
	}
	return victim
}

func (j *Journal) persistState() error {
	data, err := json.Marshal(j.state)
	if err != nil {
		return fmt.Errorf("encode persistent node state: %w", err)
	}
	if err := atomicWrite(filepath.Join(j.dir, "node-state.json"), data); err != nil {
		return fmt.Errorf("persist device identity and sequence: %w", err)
	}
	return nil
}

func (j *Journal) recover() error {
	entries, err := os.ReadDir(j.dir)
	if err != nil {
		return fmt.Errorf("list journal segments: %w", err)
	}
	acked := make(map[string]bool)
	for _, file := range entries {
		if strings.HasPrefix(file.Name(), "ack-") {
			acked[strings.TrimPrefix(file.Name(), "ack-")] = true
		}
	}
	for _, file := range entries {
		if !strings.HasPrefix(file.Name(), journalSegmentPrefix) || file.IsDir() {
			continue
		}
		seqText := strings.TrimSuffix(strings.TrimPrefix(file.Name(), journalSegmentPrefix), ".log")
		sequence, parseErr := strconv.ParseUint(seqText, 10, 64)
		if parseErr != nil {
			j.recovery.Corrupted++
			j.recovery.Losses = append(j.recovery.Losses, LossEvent{Reason: "unparseable segment filename: " + file.Name()})
			if err := quarantineSegment(j.dir, file.Name()); err != nil {
				return fmt.Errorf("quarantine unparseable journal segment %q: %w", file.Name(), err)
			}
			continue
		}
		path := filepath.Join(j.dir, file.Name())
		if acked[fmt.Sprintf("%020d", sequence)] {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("finish acknowledged recovery for sequence %d: %w", sequence, err)
			}
			continue
		}
		payload, complete, frameErr := readJournalFrame(path)
		if frameErr != nil {
			j.recovery.Corrupted++
			reason := "corrupt journal segment"
			if !complete {
				j.recovery.Incomplete++
				reason = "incomplete trailing journal segment"
			}
			j.recovery.Losses = append(j.recovery.Losses, LossEvent{Sequence: sequence, Reason: reason + ": " + frameErr.Error()})
			if err := quarantineSegment(j.dir, file.Name()); err != nil {
				return fmt.Errorf("quarantine unreadable sequence %d: %w", sequence, err)
			}
			continue
		}
		var disk journalDiskEntry
		if err := json.Unmarshal(payload, &disk); err != nil {
			j.recovery.Corrupted++
			j.recovery.Losses = append(j.recovery.Losses, LossEvent{Sequence: sequence, Reason: "invalid journal JSON: " + err.Error()})
			if err := quarantineSegment(j.dir, file.Name()); err != nil {
				return fmt.Errorf("quarantine malformed sequence %d: %w", sequence, err)
			}
			continue
		}
		if disk.Record.Sequence != sequence || disk.Record.Validate() != nil {
			j.recovery.Corrupted++
			j.recovery.Losses = append(j.recovery.Losses, LossEvent{Sequence: sequence, Reason: "journal record identity or contract validation failed"})
			if err := quarantineSegment(j.dir, file.Name()); err != nil {
				return fmt.Errorf("quarantine invalid sequence %d: %w", sequence, err)
			}
			continue
		}
		size := int64(len(payload) + journalFrameOverhead)
		j.entries = append(j.entries, JournalEntry{Record: disk.Record, Priority: disk.Priority, Path: path, Bytes: size})
		j.used += size
		if sequence >= j.state.NextSequence {
			j.state.NextSequence = sequence + 1
		}
		j.recovery.Recovered++
	}
	sort.Slice(j.entries, func(a, b int) bool { return j.entries[a].Record.Sequence < j.entries[b].Record.Sequence })
	for key := range acked {
		marker := filepath.Join(j.dir, "ack-"+key)
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove recovered acknowledgement marker: %w", err)
		}
	}
	if err := j.persistState(); err != nil {
		return err
	}
	for j.used > j.capacity {
		victimIndex := j.lowestPriorityEntry()
		victim := j.entries[victimIndex]
		if err := os.Remove(victim.Path); err != nil {
			return fmt.Errorf("enforce capacity during recovery: %w", err)
		}
		j.entries = append(j.entries[:victimIndex], j.entries[victimIndex+1:]...)
		j.used -= victim.Bytes
		j.recovery.Evicted++
		j.recovery.Losses = append(j.recovery.Losses, LossEvent{
			Sequence: victim.Record.Sequence, RecordID: victim.Record.ID, Reason: "recovery capacity retention: lower priority, then oldest",
		})
	}
	return nil
}

func segmentName(sequence uint64) string {
	return fmt.Sprintf("%s%020d.log", journalSegmentPrefix, sequence)
}

func quarantineSegment(dir, fileName string) error {
	return os.Rename(filepath.Join(dir, fileName), filepath.Join(dir, "quarantine-"+fileName))
}

func writeJournalFrame(path string, payload []byte) error {
	if len(payload) > MaxPayloadBytes {
		return fmt.Errorf("journal payload exceeds maximum")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var header [journalFrameOverhead]byte
	binary.LittleEndian.PutUint32(header[:4], uint32(len(payload)))
	binary.LittleEndian.PutUint32(header[4:], crc32.ChecksumIEEE(payload))
	if err := writeFull(file, header[:]); err != nil {
		_ = file.Close()
		return err
	}
	if err := writeFull(file, payload); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func readJournalFrame(path string) ([]byte, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if info.Size() > MaxPayloadBytes+journalFrameOverhead {
		return nil, true, fmt.Errorf("segment exceeds maximum size")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxPayloadBytes+journalFrameOverhead+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) < journalFrameOverhead {
		return nil, false, fmt.Errorf("incomplete frame header")
	}
	length := int(binary.LittleEndian.Uint32(data[:4]))
	if length > MaxPayloadBytes {
		return nil, true, fmt.Errorf("frame length exceeds maximum")
	}
	if len(data) != journalFrameOverhead+length {
		return nil, false, fmt.Errorf("frame length mismatch: declared %d, actual %d", length, len(data)-journalFrameOverhead)
	}
	payload := data[journalFrameOverhead:]
	if crc32.ChecksumIEEE(payload) != binary.LittleEndian.Uint32(data[4:8]) {
		return nil, true, fmt.Errorf("frame CRC mismatch")
	}
	return payload, true, nil
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "state-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	if err := writeFull(temp, data); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempPath)
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		_ = os.Remove(tempPath)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	return nil
}

func writeSyncedFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil
		}
		return err
	}
	if err := writeFull(file, data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func writeFull(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := writer.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
