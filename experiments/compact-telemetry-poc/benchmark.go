package telemetry

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"runtime/debug"
	"time"
)

type BenchmarkCase struct {
	ID       string
	Duration time.Duration
	Interval time.Duration
}

type BenchmarkRow struct {
	DatasetID            string  `json:"dataset_id"`
	Variant              string  `json:"variant"`
	Format               string  `json:"format"`
	Form                 string  `json:"form"`
	BlockRecords         int     `json:"block_records"`
	Observations         uint64  `json:"observations"`
	SamplingInstants     uint64  `json:"sampling_instants"`
	PayloadBytes         uint64  `json:"payload_bytes"`
	BytesPerObservation  float64 `json:"bytes_per_observation"`
	BytesPerSample       float64 `json:"bytes_per_sampling_instant"`
	FramingBytes         uint64  `json:"header_and_framing_bytes"`
	JournalBytes         uint64  `json:"persistent_journal_content_bytes"`
	JournalFramingBytes  uint64  `json:"journal_framing_bytes"`
	RequestCount         uint64  `json:"http_request_count"`
	EncodeNanoseconds    int64   `json:"encode_nanoseconds"`
	DecodeNanoseconds    int64   `json:"decode_nanoseconds"`
	EncodeRecordsPerSec  float64 `json:"encode_records_per_second"`
	DecodeRecordsPerSec  float64 `json:"decode_records_per_second"`
	AllocationCount      uint64  `json:"allocation_count"`
	AllocatedBytes       uint64  `json:"allocated_bytes"`
	RoundTripEquivalent  bool    `json:"round_trip_equivalent"`
	MeasurementIteration int     `json:"measurement_iteration"`
}

func BenchmarkCases() []BenchmarkCase {
	day := 24 * time.Hour
	return []BenchmarkCase{
		{ID: "B01-1d-1m", Duration: day, Interval: time.Minute},
		{ID: "B01-1d-5m", Duration: day, Interval: 5 * time.Minute},
		{ID: "B01-1d-15m", Duration: day, Interval: 15 * time.Minute},
		{ID: "B01-1d-60m", Duration: day, Interval: time.Hour},
		{ID: "B02-30d-5m", Duration: 30 * day, Interval: 5 * time.Minute},
		{ID: "B02-30d-15m", Duration: 30 * day, Interval: 15 * time.Minute},
		{ID: "B03-90d-15m", Duration: 90 * day, Interval: 15 * time.Minute},
		{ID: "B03-90d-60m", Duration: 90 * day, Interval: time.Hour},
		{ID: "B04-180d-15m", Duration: 180 * day, Interval: 15 * time.Minute},
		{ID: "B04-180d-60m", Duration: 180 * day, Interval: time.Hour},
		{ID: "B05-365d-15m", Duration: 365 * day, Interval: 15 * time.Minute},
		{ID: "B05-365d-60m", Duration: 365 * day, Interval: time.Hour},
		{ID: "B06-365d-1m", Duration: 365 * day, Interval: time.Minute},
	}
}

func DatasetConfigFor(c BenchmarkCase, irregular bool, seed int64) DatasetConfig {
	variant := "regular"
	if irregular {
		variant = "irregular"
	}
	return DatasetConfig{
		Name: c.ID + "-" + variant, Seed: seed,
		Start:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Duration: c.Duration, Interval: c.Interval, Irregular: irregular,
		ProviderID: "synthetic-telemetry-generator-v1",
		DeviceID:   "2f1e2d38-7815-4c89-8b02-3a4da3c39992",
		SiteID:     "synthetic-balcony", Support: "single-plant-container",
	}
}

type BenchmarkForm struct {
	Format string
	Form   string
	Block  int
	Codec  Codec
}

func BenchmarkForms(blockSize int) []BenchmarkForm {
	return []BenchmarkForm{
		{Format: "C01 JSON Lines", Form: "individual", Codec: JSONCodec{}},
		{Format: "C01 grouped JSON", Form: "shared-metadata block", Block: blockSize, Codec: JSONCodec{}},
		{Format: "C02 CBOR", Form: "individual", Codec: CBORCodec{}},
		{Format: "C02 CBOR", Form: "shared-metadata block", Block: blockSize, Codec: CBORCodec{}},
		{Format: "C03 Protocol Buffers", Form: "individual", Codec: ProtoCodec{}},
		{Format: "C03 Protocol Buffers", Form: "shared-metadata block", Block: blockSize, Codec: ProtoCodec{}},
		{Format: "C04 custom packed", Form: "versioned block", Block: blockSize, Codec: CustomCodec{}},
	}
}

func RunBenchmark(config DatasetConfig, form BenchmarkForm, iteration int) (DatasetManifest, BenchmarkRow, error) {
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		return DatasetManifest{}, BenchmarkRow{}, err
	}
	row := BenchmarkRow{
		DatasetID: config.Name, Format: form.Format, Form: form.Form,
		BlockRecords: form.Block, MeasurementIteration: iteration,
		RoundTripEquivalent: true,
	}
	var records uint64
	var recordDataBytes uint64
	var journalBytes uint64
	var journalFraming uint64
	var batch []Record
	var batchMetadata Metadata
	var latestRecord uint64
	before := runtime.MemStats{}
	after := runtime.MemStats{}
	runtime.GC()
	runtime.ReadMemStats(&before)
	for {
		record, ok, err := generator.Next()
		if err != nil {
			return DatasetManifest{}, row, err
		}
		if !ok {
			break
		}
		records++
		latestRecord = record.Sequence
		row.SamplingInstants = uint64(config.Duration / config.Interval)
		diskBytes, err := json.Marshal(journalDiskEntry{Record: record, Priority: PriorityNormal})
		if err != nil {
			return DatasetManifest{}, row, err
		}
		journalBytes += uint64(len(diskBytes) + journalFrameOverhead)
		journalFraming += journalFrameOverhead
		if form.Block == 0 {
			encodeStart := time.Now()
			raw, err := form.Codec.EncodeRecord(record)
			row.EncodeNanoseconds += time.Since(encodeStart).Nanoseconds()
			if err != nil {
				return DatasetManifest{}, row, err
			}
			recordDataBytes += uint64(len(raw))
			frame := uint64(0)
			if form.Format == "C01 JSON Lines" {
				frame = 1
			} else {
				frame = 4
			}
			row.PayloadBytes += uint64(len(raw)) + frame
			row.FramingBytes += frame
			decodeStart := time.Now()
			decoded, err := form.Codec.DecodeRecord(raw)
			row.DecodeNanoseconds += time.Since(decodeStart).Nanoseconds()
			if err != nil {
				return DatasetManifest{}, row, err
			}
			if !reflect.DeepEqual(record, decoded) {
				row.RoundTripEquivalent = false
				return DatasetManifest{}, row, fmt.Errorf("%s record round trip differs at sequence %d", form.Codec.Name(), record.Sequence)
			}
		} else {
			if len(batch) == 0 {
				batchMetadata = metadataFor(config.DeviceID, record.Observation)
			}
			batch = append(batch, record)
			if len(batch) == form.Block {
				if err := measureBlock(form.Codec, batchMetadata, batch, &row, &recordDataBytes); err != nil {
					return DatasetManifest{}, row, err
				}
				batch = batch[:0]
			}
		}
	}
	if len(batch) > 0 {
		if err := measureBlock(form.Codec, batchMetadata, batch, &row, &recordDataBytes); err != nil {
			return DatasetManifest{}, row, err
		}
	}
	runtime.ReadMemStats(&after)
	row.Observations = records
	stateBytes, _ := json.Marshal(journalState{DeviceID: config.DeviceID, NextSequence: latestRecord + 1})
	row.JournalBytes = journalBytes + uint64(len(stateBytes))
	row.JournalFramingBytes = journalFraming
	if form.Block > 0 {
		row.RequestCount = uint64(math.Ceil(float64(records) / float64(form.Block)))
	} else {
		row.RequestCount = uint64(math.Ceil(float64(records) / 256))
	}
	if records > 0 {
		row.BytesPerObservation = float64(row.PayloadBytes) / float64(records)
		samples := float64(config.Duration / config.Interval)
		row.BytesPerSample = float64(row.PayloadBytes) / samples
		if row.EncodeNanoseconds == 0 {
			row.EncodeNanoseconds = 1
		}
		if row.DecodeNanoseconds == 0 {
			row.DecodeNanoseconds = 1
		}
		row.EncodeRecordsPerSec = float64(records) / (float64(row.EncodeNanoseconds) / float64(time.Second))
		row.DecodeRecordsPerSec = float64(records) / (float64(row.DecodeNanoseconds) / float64(time.Second))
	}
	if form.Block > 0 {
		row.FramingBytes = row.PayloadBytes - recordDataBytes
	}
	if after.TotalAlloc >= before.TotalAlloc {
		row.AllocatedBytes = after.TotalAlloc - before.TotalAlloc
	}
	if after.Mallocs >= before.Mallocs {
		row.AllocationCount = after.Mallocs - before.Mallocs
	}
	return generator.Manifest(), row, nil
}

func measureBlock(codec Codec, metadata Metadata, records []Record, row *BenchmarkRow, recordBytes *uint64) error {
	encodeStart := time.Now()
	raw, err := codec.EncodeBlock(metadata, records)
	row.EncodeNanoseconds += time.Since(encodeStart).Nanoseconds()
	if err != nil {
		return err
	}
	row.PayloadBytes += uint64(len(raw))
	decodeStart := time.Now()
	decoded, err := codec.DecodeBlock(raw)
	row.DecodeNanoseconds += time.Since(decodeStart).Nanoseconds()
	if err != nil {
		return err
	}
	if len(decoded.Records) != len(records) {
		return fmt.Errorf("%s block record count changed", codec.Name())
	}
	for i := range records {
		if !reflect.DeepEqual(records[i], decoded.Records[i]) {
			return fmt.Errorf("%s block round trip differs at sequence %d", codec.Name(), records[i].Sequence)
		}
		var encoded []byte
		switch codec.(type) {
		case JSONCodec:
			encoded, err = json.Marshal(blockRecord{
				ID: records[i].ID, Sequence: records[i].Sequence, Metric: records[i].Observation.Metric,
				Value: records[i].Observation.Value, Unit: records[i].Observation.Unit,
				Timestamp: records[i].Observation.Timestamp, QualityStatus: records[i].Observation.QualityStatus,
			})
		case CBORCodec:
			encoded, err = canonicalCBOR.Marshal(blockRecord{
				ID: records[i].ID, Sequence: records[i].Sequence, Metric: records[i].Observation.Metric,
				Value: records[i].Observation.Value, Unit: records[i].Observation.Unit,
				Timestamp: records[i].Observation.Timestamp, QualityStatus: records[i].Observation.QualityStatus,
			})
		case ProtoCodec:
			encoded = marshalProtoRecord(records[i], false)
		case CustomCodec:
			encoded = nil
		}
		if err != nil {
			return err
		}
		if encoded != nil {
			*recordBytes += uint64(len(encoded))
		} else {
			*recordBytes += 41
			if records[i].Observation.Value != nil {
				*recordBytes += 8
			}
		}
	}
	row.RequestCount++
	return nil
}

func EstimatePeakMemoryNote() string {
	debug.FreeOSMemory()
	return "Peak memory is not measured; allocation counters are aggregate total allocations."
}

func ValidateBenchmarkCase(row BenchmarkRow) error {
	if row.Observations == 0 || !row.RoundTripEquivalent || row.PayloadBytes == 0 {
		return fmt.Errorf("benchmark output failed observation, fidelity, or size validation")
	}
	if math.IsNaN(row.BytesPerObservation) || math.IsInf(row.BytesPerObservation, 0) {
		return fmt.Errorf("invalid bytes-per-observation result")
	}
	return nil
}
