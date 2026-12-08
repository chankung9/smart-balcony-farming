package telemetry

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	FormatVersion = 1
	SchemaVersion = 1
)

type SpatialContext struct {
	SiteID  string `json:"site_id" cbor:"site_id"`
	Support string `json:"support" cbor:"support"`
}

type Observation struct {
	Metric             string         `json:"metric" cbor:"metric"`
	Value              *float64       `json:"value" cbor:"value"`
	Unit               string         `json:"unit" cbor:"unit"`
	Timestamp          string         `json:"timestamp" cbor:"timestamp"`
	ProviderID         string         `json:"provider_id" cbor:"provider_id"`
	SourceType         string         `json:"source_type" cbor:"source_type"`
	QualityStatus      string         `json:"quality_status" cbor:"quality_status"`
	SpatialContext     SpatialContext `json:"spatial_context" cbor:"spatial_context"`
	TemporalResolution string         `json:"temporal_resolution" cbor:"temporal_resolution"`
}

type Record struct {
	ID          string      `json:"record_id" cbor:"record_id"`
	Sequence    uint64      `json:"sequence" cbor:"sequence"`
	Observation Observation `json:"observation" cbor:"observation"`
}

type Metadata struct {
	DeviceID           string         `json:"device_id" cbor:"device_id"`
	ProviderID         string         `json:"provider_id" cbor:"provider_id"`
	SourceType         string         `json:"source_type" cbor:"source_type"`
	SpatialContext     SpatialContext `json:"spatial_context" cbor:"spatial_context"`
	TemporalResolution string         `json:"temporal_resolution" cbor:"temporal_resolution"`
}

type Block struct {
	FormatVersion int      `json:"format_version" cbor:"format_version"`
	SchemaVersion int      `json:"schema_version" cbor:"schema_version"`
	Metadata      Metadata `json:"metadata" cbor:"metadata"`
	Records       []Record `json:"records" cbor:"records"`
}

type blockRecord struct {
	ID            string   `json:"record_id" cbor:"record_id"`
	Sequence      uint64   `json:"sequence" cbor:"sequence"`
	Metric        string   `json:"metric" cbor:"metric"`
	Value         *float64 `json:"value" cbor:"value"`
	Unit          string   `json:"unit" cbor:"unit"`
	Timestamp     string   `json:"timestamp" cbor:"timestamp"`
	QualityStatus string   `json:"quality_status" cbor:"quality_status"`
}

type blockWire struct {
	FormatVersion int           `json:"format_version" cbor:"format_version"`
	SchemaVersion int           `json:"schema_version" cbor:"schema_version"`
	Metadata      Metadata      `json:"metadata" cbor:"metadata"`
	Records       []blockRecord `json:"records" cbor:"records"`
}

type Codec interface {
	Name() string
	EncodeRecord(Record) ([]byte, error)
	DecodeRecord([]byte) (Record, error)
	EncodeBlock(Metadata, []Record) ([]byte, error)
	DecodeBlock([]byte) (Block, error)
}

var resolutionPattern = regexp.MustCompile(`^P(?:[1-9][0-9]*D|T[1-9][0-9]*[HMS])$`)

var metricUnits = map[string]string{
	"soil_water_content":             "m3/m3",
	"irrigation_depth":               "mm",
	"evapotranspiration":             "mm",
	"transpiration_deficit_fraction": "1",
	"biomass":                        "t/ha",
	"dry_yield":                      "t/ha",
}

func (o Observation) Validate() error {
	for _, field := range []string{
		o.Metric, o.Unit, o.Timestamp, o.ProviderID, o.SourceType, o.QualityStatus,
		o.SpatialContext.SiteID, o.SpatialContext.Support, o.TemporalResolution,
	} {
		if !utf8.ValidString(field) {
			return fmt.Errorf("observation contains invalid UTF-8")
		}
	}
	unit, ok := metricUnits[o.Metric]
	if !ok {
		return fmt.Errorf("unsupported metric %q", o.Metric)
	}
	if o.Unit != unit {
		return fmt.Errorf("metric %q requires unit %q", o.Metric, unit)
	}
	switch o.QualityStatus {
	case "valid":
		if o.Value == nil || math.IsNaN(*o.Value) || math.IsInf(*o.Value, 0) || *o.Value < 0 {
			return fmt.Errorf("valid observation requires a finite nonnegative value")
		}
		if (o.Metric == "soil_water_content" || o.Metric == "transpiration_deficit_fraction") && *o.Value > 1 {
			return fmt.Errorf("metric %q exceeds its contract range", o.Metric)
		}
	case "missing", "invalid", "unsupported":
		if o.Value != nil {
			return fmt.Errorf("%s observation must have a null value", o.QualityStatus)
		}
	default:
		return fmt.Errorf("invalid quality status %q", o.QualityStatus)
	}
	switch o.SourceType {
	case "simulation", "mock", "sensor", "external_api":
	default:
		return fmt.Errorf("invalid source type %q", o.SourceType)
	}
	if strings.TrimSpace(o.ProviderID) == "" {
		return fmt.Errorf("provider_id is required")
	}
	if strings.TrimSpace(o.SpatialContext.SiteID) == "" || strings.TrimSpace(o.SpatialContext.Support) == "" {
		return fmt.Errorf("spatial_context requires site_id and support")
	}
	if !resolutionPattern.MatchString(o.TemporalResolution) {
		return fmt.Errorf("invalid temporal resolution %q", o.TemporalResolution)
	}
	if _, err := time.Parse(time.RFC3339Nano, o.Timestamp); err != nil {
		return fmt.Errorf("invalid observation timestamp: %w", err)
	}
	return nil
}

func (r Record) Validate() error {
	if _, err := uuidBytes(r.ID); err != nil {
		return fmt.Errorf("invalid record_id: %w", err)
	}
	if r.Sequence == 0 {
		return fmt.Errorf("sequence must be positive")
	}
	return r.Observation.Validate()
}

func (m Metadata) Validate() error {
	for _, field := range []string{
		m.DeviceID, m.ProviderID, m.SourceType, m.SpatialContext.SiteID,
		m.SpatialContext.Support, m.TemporalResolution,
	} {
		if !utf8.ValidString(field) {
			return fmt.Errorf("metadata contains invalid UTF-8")
		}
	}
	if strings.TrimSpace(m.DeviceID) == "" {
		return fmt.Errorf("device_id is required")
	}
	if strings.TrimSpace(m.ProviderID) == "" {
		return fmt.Errorf("provider_id is required")
	}
	if strings.TrimSpace(m.SpatialContext.SiteID) == "" || strings.TrimSpace(m.SpatialContext.Support) == "" {
		return fmt.Errorf("spatial context is required")
	}
	return nil
}

func metadataFor(deviceID string, o Observation) Metadata {
	return Metadata{
		DeviceID: deviceID, ProviderID: o.ProviderID, SourceType: o.SourceType,
		SpatialContext: o.SpatialContext, TemporalResolution: o.TemporalResolution,
	}
}

func validateBlock(metadata Metadata, records []Record) error {
	if err := metadata.Validate(); err != nil {
		return err
	}
	if len(records) == 0 || len(records) > MaxBlockRecords {
		return fmt.Errorf("block record count must be between 1 and %d", MaxBlockRecords)
	}
	for i, record := range records {
		if err := record.Validate(); err != nil {
			return fmt.Errorf("record %d: %w", i, err)
		}
		if got := metadataFor(metadata.DeviceID, record.Observation); got != metadata {
			return fmt.Errorf("record %d does not share block metadata", i)
		}
	}
	return nil
}

func toBlockWire(metadata Metadata, records []Record) blockWire {
	wireRecords := make([]blockRecord, len(records))
	for i, record := range records {
		o := record.Observation
		wireRecords[i] = blockRecord{
			ID: record.ID, Sequence: record.Sequence, Metric: o.Metric, Value: o.Value,
			Unit: o.Unit, Timestamp: o.Timestamp, QualityStatus: o.QualityStatus,
		}
	}
	return blockWire{FormatVersion: FormatVersion, SchemaVersion: SchemaVersion, Metadata: metadata, Records: wireRecords}
}

func fromBlockWire(wire blockWire) (Block, error) {
	records := make([]Record, len(wire.Records))
	for i, compact := range wire.Records {
		records[i] = Record{
			ID: compact.ID, Sequence: compact.Sequence,
			Observation: Observation{
				Metric: compact.Metric, Value: compact.Value, Unit: compact.Unit,
				Timestamp: compact.Timestamp, ProviderID: wire.Metadata.ProviderID,
				SourceType: wire.Metadata.SourceType, QualityStatus: compact.QualityStatus,
				SpatialContext:     wire.Metadata.SpatialContext,
				TemporalResolution: wire.Metadata.TemporalResolution,
			},
		}
	}
	block := Block{FormatVersion: wire.FormatVersion, SchemaVersion: wire.SchemaVersion, Metadata: wire.Metadata, Records: records}
	if err := validateBlock(block.Metadata, block.Records); err != nil {
		return Block{}, err
	}
	return block, nil
}

const MaxBlockRecords = 1024
const MaxPayloadBytes = 1 << 20

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate UUID: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUID(b), nil
}

func formatUUID(b [16]byte) string {
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}

func uuidBytes(s string) ([16]byte, error) {
	var out [16]byte
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return out, fmt.Errorf("invalid UUID %q", s)
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(raw) != len(out) {
		return out, fmt.Errorf("invalid UUID %q", s)
	}
	copy(out[:], raw)
	if out[6]>>4 != 4 || out[8]&0xc0 != 0x80 {
		return [16]byte{}, fmt.Errorf("UUID %q is not RFC 4122 version 4", s)
	}
	return out, nil
}
