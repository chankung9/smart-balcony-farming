package contracts

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

type Observation struct {
	Metric             string         `json:"metric"`
	Value              *float64       `json:"value"`
	Unit               string         `json:"unit"`
	Timestamp          string         `json:"timestamp"`
	ProviderID         string         `json:"provider_id"`
	SourceType         string         `json:"source_type"`
	QualityStatus      string         `json:"quality_status"`
	SpatialContext     map[string]any `json:"spatial_context"`
	TemporalResolution string         `json:"temporal_resolution"`
}

type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type Message struct {
	MessageID    string        `json:"message_id"`
	DeviceID     string        `json:"device_id"`
	Type         string        `json:"type"`
	Sequence     int64         `json:"sequence"`
	Observations []Observation `json:"observations,omitempty"`
	SentAt       time.Time     `json:"sent_at"`
}

var temporalResolutionPattern = regexp.MustCompile(`^P(?:[1-9][0-9]*D|T[1-9][0-9]*[HMS])$`)

func (o Observation) Validate() (time.Time, error) {
	specs := map[string]struct {
		unit string
		max  float64
	}{
		"soil_water_content":             {"m3/m3", 1},
		"irrigation_depth":               {"mm", math.Inf(1)},
		"evapotranspiration":             {"mm", math.Inf(1)},
		"transpiration_deficit_fraction": {"1", 1},
		"biomass":                        {"t/ha", math.Inf(1)},
		"dry_yield":                      {"t/ha", math.Inf(1)},
	}
	spec, ok := specs[o.Metric]
	if !ok {
		return time.Time{}, fmt.Errorf("unsupported metric %q", o.Metric)
	}
	if o.Unit != spec.unit {
		return time.Time{}, fmt.Errorf("metric %q requires unit %q", o.Metric, spec.unit)
	}
	switch o.QualityStatus {
	case "valid", "missing", "invalid", "unsupported":
	default:
		return time.Time{}, fmt.Errorf("invalid quality status %q", o.QualityStatus)
	}
	if o.QualityStatus == "valid" {
		if o.Value == nil || math.IsNaN(*o.Value) || math.IsInf(*o.Value, 0) ||
			*o.Value < 0 || *o.Value > spec.max {
			return time.Time{}, fmt.Errorf("valid observation has an absent or out-of-range value")
		}
	} else if o.Value != nil {
		return time.Time{}, fmt.Errorf("%s observation must have a null value", o.QualityStatus)
	}
	switch o.SourceType {
	case "simulation", "mock", "sensor", "external_api":
	default:
		return time.Time{}, fmt.Errorf("invalid source type %q", o.SourceType)
	}
	if strings.TrimSpace(o.ProviderID) == "" {
		return time.Time{}, fmt.Errorf("provider_id is required")
	}
	if !temporalResolutionPattern.MatchString(o.TemporalResolution) {
		return time.Time{}, fmt.Errorf("invalid temporal resolution %q", o.TemporalResolution)
	}
	if o.SpatialContext == nil {
		return time.Time{}, fmt.Errorf("spatial_context requires site_id and support")
	}
	if nonEmptyString(o.SpatialContext["site_id"]) == "" || nonEmptyString(o.SpatialContext["support"]) == "" {
		return time.Time{}, fmt.Errorf("spatial_context requires site_id and support")
	}
	timestamp, err := time.Parse(time.RFC3339Nano, o.Timestamp)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid observation timestamp: %w", err)
	}
	return timestamp, nil
}

func nonEmptyString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func CloneObservation(in Observation) (Observation, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return Observation{}, err
	}
	var out Observation
	if err := json.Unmarshal(data, &out); err != nil {
		return Observation{}, err
	}
	return out, nil
}
