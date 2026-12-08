package telemetry

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"time"
)

const GeneratorVersion = "1.0.0"

var metricDefinitions = []struct {
	Metric string `json:"metric"`
	Unit   string `json:"unit"`
}{
	{"soil_water_content", "m3/m3"},
	{"irrigation_depth", "mm"},
	{"evapotranspiration", "mm"},
	{"transpiration_deficit_fraction", "1"},
	{"biomass", "t/ha"},
}

type DatasetConfig struct {
	Name       string        `json:"name"`
	Seed       int64         `json:"seed"`
	Start      time.Time     `json:"start"`
	Duration   time.Duration `json:"duration"`
	Interval   time.Duration `json:"interval"`
	Irregular  bool          `json:"irregular"`
	ProviderID string        `json:"provider_id"`
	DeviceID   string        `json:"device_id"`
	SiteID     string        `json:"site_id"`
	Support    string        `json:"support"`
}

type DatasetManifest struct {
	GeneratorVersion string        `json:"generator_version"`
	Config           DatasetConfig `json:"configuration"`
	ObservationCount uint64        `json:"observation_count"`
	CanonicalSHA256  string        `json:"canonical_sha256"`
	TimestampStart   string        `json:"timestamp_start"`
	TimestampEnd     string        `json:"timestamp_end"`
	Metrics          []struct {
		Metric string `json:"metric"`
		Unit   string `json:"unit"`
	} `json:"metric_definitions"`
	QualityCounts map[string]uint64 `json:"quality_state_distribution"`
	Synthetic     bool              `json:"synthetic"`
}

type DatasetGenerator struct {
	config       DatasetConfig
	idSeed       int64
	instants     uint64
	index        uint64
	metricIndex  int
	seq          uint64
	checksum     hash.Hash
	qualityCount map[string]uint64
	startText    string
	endText      string
}

func NewDatasetGenerator(config DatasetConfig) (*DatasetGenerator, error) {
	if config.Interval <= 0 || config.Duration <= 0 || config.Duration%config.Interval != 0 {
		return nil, fmt.Errorf("duration must be a positive multiple of interval")
	}
	if config.Name == "" || config.ProviderID == "" || config.DeviceID == "" || config.SiteID == "" || config.Support == "" {
		return nil, fmt.Errorf("dataset name, provenance, and spatial metadata are required")
	}
	count := uint64(config.Duration / config.Interval)
	identityConfig, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("canonicalize identity configuration: %w", err)
	}
	identityHash := sha256.Sum256(identityConfig)
	return &DatasetGenerator{
		config: config, instants: count,
		idSeed:   int64(binary.LittleEndian.Uint64(identityHash[:8])),
		checksum: sha256.New(), qualityCount: map[string]uint64{
			"valid": 0, "missing": 0, "invalid": 0, "unsupported": 0,
		},
	}, nil
}

func (g *DatasetGenerator) Next() (Record, bool, error) {
	if g.index >= g.instants && g.metricIndex == 0 {
		return Record{}, false, nil
	}
	if g.metricIndex == 0 {
		g.index++
	}
	idx := g.index - 1
	timestamp := g.sampleTime(idx).Format(time.RFC3339Nano)
	metric := metricDefinitions[g.metricIndex]
	quality, value := g.valueAndQuality(idx, g.metricIndex)
	var valuePtr *float64
	if quality == "valid" {
		valuePtr = &value
	}
	var rawID [16]byte
	binary.LittleEndian.PutUint64(rawID[:8], deterministicWord(g.idSeed, g.seq*2))
	binary.LittleEndian.PutUint64(rawID[8:], deterministicWord(g.idSeed, g.seq*2+1))
	rawID[6] = (rawID[6] & 0x0f) | 0x40
	rawID[8] = (rawID[8] & 0x3f) | 0x80
	g.seq++
	observation := Observation{
		Metric: metric.Metric, Value: valuePtr, Unit: metric.Unit, Timestamp: timestamp,
		ProviderID: g.config.ProviderID, SourceType: "simulation", QualityStatus: quality,
		SpatialContext:     SpatialContext{SiteID: g.config.SiteID, Support: g.config.Support},
		TemporalResolution: durationResolution(g.config.Interval),
	}
	record := Record{ID: formatUUID(rawID), Sequence: g.seq, Observation: observation}
	if err := record.Validate(); err != nil {
		return Record{}, false, fmt.Errorf("generated invalid record %d: %w", g.seq, err)
	}
	canonical, err := json.Marshal(record)
	if err != nil {
		return Record{}, false, fmt.Errorf("canonicalize record: %w", err)
	}
	_, _ = g.checksum.Write(canonical)
	_, _ = g.checksum.Write([]byte{'\n'})
	g.qualityCount[quality]++
	if g.startText == "" {
		g.startText = timestamp
	}
	g.endText = timestamp
	g.metricIndex++
	if g.metricIndex == len(metricDefinitions) {
		g.metricIndex = 0
	}
	return record, true, nil
}

func (g *DatasetGenerator) Manifest() DatasetManifest {
	metrics := make([]struct {
		Metric string `json:"metric"`
		Unit   string `json:"unit"`
	}, len(metricDefinitions))
	copy(metrics, metricDefinitions)
	return DatasetManifest{
		GeneratorVersion: GeneratorVersion, Config: g.config, ObservationCount: g.seq,
		CanonicalSHA256: hex.EncodeToString(g.checksum.Sum(nil)),
		TimestampStart:  g.startText, TimestampEnd: g.endText,
		Metrics: metrics, QualityCounts: g.qualityCount, Synthetic: true,
	}
}

func (g *DatasetGenerator) sampleTime(index uint64) time.Time {
	offset := time.Duration(index) * g.config.Interval
	if g.config.Irregular && index > 0 {
		jitterBound := g.config.Interval / 8
		if jitterBound > 0 {
			span := uint64(2*jitterBound) + 1
			jitter := time.Duration(deterministicWord(g.config.Seed^0x5deece66d, index)%span) - jitterBound
			offset += jitter
		}
	}
	return g.config.Start.Add(offset)
}

func deterministicWord(seed int64, counter uint64) uint64 {
	value := uint64(seed) + 0x9e3779b97f4a7c15*(counter+1)
	value = (value ^ (value >> 30)) * 0xbf58476d1ce4e5b9
	value = (value ^ (value >> 27)) * 0x94d049bb133111eb
	return value ^ (value >> 31)
}

func (g *DatasetGenerator) valueAndQuality(instant uint64, metric int) (string, float64) {
	pattern := (instant*5 + uint64(metric)) % 100
	if pattern == 0 {
		return "valid", 0
	}
	switch pattern {
	case 1, 21, 41:
		return "missing", 0
	case 2, 22:
		return "invalid", 0
	case 3, 23:
		return "unsupported", 0
	}
	phase := float64((instant/4+uint64(metric)*13)%97) / 96
	var value float64
	switch metric {
	case 0:
		value = 0.1 + 0.8*phase
	case 1:
		value = 0.5 + float64((instant+uint64(metric))%11)*0.25
	case 2:
		value = 0.1 + float64((instant/3+uint64(metric))%17)*0.1
	case 3:
		value = phase
	case 4:
		value = 0.2 + float64((instant/6)%53)*0.1
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "invalid", 0
	}
	return "valid", value
}

func durationResolution(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("P%dD", int64(d/(24*time.Hour)))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("PT%dH", int64(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("PT%dM", int64(d/time.Minute))
	}
	return fmt.Sprintf("PT%dS", int64(d/time.Second))
}
