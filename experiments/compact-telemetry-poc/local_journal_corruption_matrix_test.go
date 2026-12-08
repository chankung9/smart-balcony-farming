package telemetry

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestLocalJournalCorruptionMatrix(t *testing.T) {
	tests := []struct {
		name            string
		expectedIndexes []int
		expectedReason  string
		mutate          func(*testing.T, string, string, []byte) []byte
	}{
		{
			name: "invalid segment filename", expectedIndexes: nil, expectedReason: "filename",
			mutate: func(t *testing.T, dir, segment string, data []byte) []byte {
				t.Helper()
				target := filepath.Join(filepath.Dir(segment), "block-segment-invalid-name")
				if err := os.Rename(segment, target); err != nil {
					t.Fatal(err)
				}
				return nil
			},
		},
		{
			name: "invalid frame magic", expectedIndexes: []int{0}, expectedReason: "invalid segment frame magic",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				data[offset] ^= 0xff
				return data
			},
		},
		{
			name: "zero frame length", expectedIndexes: []int{0}, expectedReason: "invalid segment frame payload length",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				binary.LittleEndian.PutUint32(data[offset+4:offset+8], 0)
				return data
			},
		},
		{
			name: "oversized frame length", expectedIndexes: []int{0}, expectedReason: "invalid segment frame payload length",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				binary.LittleEndian.PutUint32(data[offset+4:offset+8], MaxPayloadBytes+1)
				return data
			},
		},
		{
			name: "truncated middle frame header", expectedIndexes: []int{0}, expectedReason: "incomplete segment frame",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				return data[:offset+5]
			},
		},
		{
			name: "truncated final frame payload", expectedIndexes: []int{0, 1}, expectedReason: "incomplete segment frame",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				return data[:len(data)-5]
			},
		},
		{
			name: "corrupted payload", expectedIndexes: []int{0, 2}, expectedReason: "checksum mismatch",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				length := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
				data[offset+segmentFrameHeaderBytes+length-1] ^= 0x80
				return data
			},
		},
		{
			name: "invalid checksum", expectedIndexes: []int{0, 2}, expectedReason: "checksum mismatch",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				offset := segmentFrameOffset(t, data, 1)
				data[offset+8] ^= 0x01
				return data
			},
		},
		{
			name: "unsupported codec with valid frame checksum", expectedIndexes: []int{0, 2}, expectedReason: "codec does not match",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				return rewriteMiddleFramePayload(t, data, func(envelope []byte) []byte {
					nameLength := int(envelope[0])
					if string(envelope[1:1+nameLength]) != (JSONLBlockCodec{}).Name() {
						t.Fatalf("unexpected fixture codec envelope %q", envelope[1:1+nameLength])
					}
					copy(envelope[1:1+nameLength], "bad-codec")
					return envelope
				})
			},
		},
		{
			name:            "invalid embedded schema reference with valid frame checksum",
			expectedIndexes: []int{0, 2}, expectedReason: "schema",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				return rewriteMiddleFramePayload(t, data, func(envelope []byte) []byte {
					nameLength := int(envelope[0])
					payload := envelope[1+nameLength:]
					old := []byte(`"schema_id":"telemetry-contract-v1"`)
					replacement := []byte(`"schema_id":"telemetry-contract-vX"`)
					if !bytes.Contains(payload, old) {
						t.Fatal("schema reference fixture not found")
					}
					payload = bytes.Replace(payload, old, replacement, 1)
					return append(append([]byte{byte(nameLength)}, envelope[1:1+nameLength]...), payload...)
				})
			},
		},
		{
			name:            "unsupported embedded schema version with valid frame checksum",
			expectedIndexes: []int{0, 2}, expectedReason: "schema",
			mutate: func(t *testing.T, _, _ string, data []byte) []byte {
				t.Helper()
				return rewriteMiddleFramePayload(t, data, func(envelope []byte) []byte {
					nameLength := int(envelope[0])
					payload := envelope[1+nameLength:]
					old := []byte(`"schema_version":1`)
					replacement := []byte(`"schema_version":2`)
					if !bytes.Contains(payload, old) {
						t.Fatal("schema version fixture not found")
					}
					payload = bytes.Replace(payload, old, replacement, 1)
					return append(append([]byte{byte(nameLength)}, envelope[1:1+nameLength]...), payload...)
				})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir, segment, limits, records := makeThreeBlockJournal(t)
			deviceID := readProtectedStateFixture(t, dir, limits).DeviceID
			data, err := os.ReadFile(segment)
			if err != nil {
				t.Fatal(err)
			}
			mutated := test.mutate(t, dir, segment, data)
			if mutated != nil {
				if err := os.WriteFile(segment, mutated, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("recover corrupted journal: %v", err)
			}
			assertCorruptionMatrixResult(t, recovered, records, test.expectedIndexes, test.expectedReason)
			if recovered.DeviceID() != deviceID || recovered.ProtectedState().NextSequence != 4 {
				t.Fatalf("corruption changed protected identity or sequence: %+v", recovered.ProtectedState())
			}
			firstLossIDs := corruptionLossIDs(t, recovered)
			if err := recovered.Close(); err != nil {
				t.Fatal(err)
			}

			restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("restart after corruption recovery: %v", err)
			}
			defer restarted.Close()
			assertCorruptionMatrixResult(t, restarted, records, test.expectedIndexes, test.expectedReason)
			if restarted.DeviceID() != deviceID || restarted.ProtectedState().NextSequence != 4 {
				t.Fatalf("repeated recovery changed protected state: %+v", restarted.ProtectedState())
			}
			secondLossIDs := corruptionLossIDs(t, restarted)
			if fmt.Sprint(firstLossIDs) != fmt.Sprint(secondLossIDs) {
				t.Fatalf("repeated recovery changed corruption accounting: first=%v second=%v",
					firstLossIDs, secondLossIDs)
			}
			continued, err := restarted.Append(records[0].Observation, RetentionP3Routine)
			if err != nil {
				t.Fatalf("safe operation after corruption recovery failed: %v", err)
			}
			if continued.Record.Sequence <= 3 || continued.Record.ID == records[0].ID {
				t.Fatalf("continued operation reused a corrupted or prior identity: %+v", continued.Record)
			}
			if _, err := restarted.Flush(); err != nil {
				t.Fatalf("flush after corruption recovery: %v", err)
			}
		})
	}
}

func rewriteMiddleFramePayload(
	t *testing.T, data []byte, rewrite func([]byte) []byte,
) []byte {
	t.Helper()
	offset := segmentFrameOffset(t, data, 1)
	length := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
	end := offset + segmentFrameHeaderBytes + length
	envelope := append([]byte(nil), data[offset+segmentFrameHeaderBytes:end]...)
	envelope = rewrite(envelope)
	var frame bytes.Buffer
	if err := writeSegmentFrame(&frame, envelope); err != nil {
		t.Fatal(err)
	}
	updated := make([]byte, 0, len(data)-length+len(envelope))
	updated = append(updated, data[:offset]...)
	updated = append(updated, frame.Bytes()...)
	updated = append(updated, data[end:]...)
	return updated
}

func assertCorruptionMatrixResult(
	t *testing.T,
	journal *LocalJournal,
	records []Record,
	expectedIndexes []int,
	expectedReason string,
) {
	t.Helper()
	var retained []string
	if err := journal.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry.Record.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var expected []string
	for _, index := range expectedIndexes {
		expected = append(expected, records[index].ID)
	}
	if fmt.Sprint(retained) != fmt.Sprint(expected) {
		t.Fatalf("unexpected records after corruption recovery: got=%v want=%v", retained, expected)
	}
	var corruptionEntries []LossLedgerEntry
	if err := journal.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "corrupt_or_incomplete_frame" || entry.Kind == "unrecoverable_segment_name" {
			corruptionEntries = append(corruptionEntries, entry)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(expectedIndexes) == 3 && len(corruptionEntries) != 0 {
		t.Fatalf("uncorrupted journal unexpectedly reported corruption: %+v", corruptionEntries)
	}
	if len(expectedIndexes) != 3 {
		if len(corruptionEntries) != 1 {
			t.Fatalf("corruption events=%d; want one explicit indeterminate event: %+v",
				len(corruptionEntries), corruptionEntries)
		}
		entry := corruptionEntries[0]
		if !entry.UnknownIdentity || !entry.UnknownCount || entry.KnownLostRecords != 0 ||
			len(entry.Records) != 0 || len(entry.IncomingRecords) != 0 {
			t.Fatalf("corruption invented identities or exact loss counts: %+v", entry)
		}
	}
	if expectedReason != "" {
		reasonFound := false
		if err := journal.LossEvents(func(entry LossLedgerEntry) error {
			if (entry.Kind == "corrupt_or_incomplete_frame" || entry.Kind == "unrecoverable_segment_name") &&
				strings.Contains(strings.ToLower(entry.Reason), strings.ToLower(expectedReason)) {
				reasonFound = true
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !reasonFound {
			t.Fatalf("corruption did not reach expected validation layer %q", expectedReason)
		}
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.QuarantineFiles > journal.limits.MaxQuarantineFiles ||
		stats.QuarantineBytes > journal.limits.MaxQuarantineBytes ||
		stats.TotalBytes > stats.TransientLimitBytes {
		t.Fatalf("corruption exceeded quarantine or total storage limits: %+v", stats)
	}
}

func corruptionLossIDs(t *testing.T, journal *LocalJournal) []string {
	t.Helper()
	var ids []string
	if err := journal.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "corrupt_or_incomplete_frame" || entry.Kind == "unrecoverable_segment_name" {
			ids = append(ids, entry.ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(ids)
	return ids
}
