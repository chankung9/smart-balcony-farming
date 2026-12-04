package main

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

type metricSpec struct {
	unit string
	max  float64
}

var metricSpecs = map[string]metricSpec{
	"soil_water_content":             {unit: "m3/m3", max: 1},
	"irrigation_depth":               {unit: "mm", max: math.Inf(1)},
	"evapotranspiration":             {unit: "mm", max: math.Inf(1)},
	"transpiration_deficit_fraction": {unit: "1", max: 1},
	"biomass":                        {unit: "t/ha", max: math.Inf(1)},
	"dry_yield":                      {unit: "t/ha", max: math.Inf(1)},
}

var temporalResolutionPattern = regexp.MustCompile(`^P(?:[1-9][0-9]*D|T[1-9][0-9]*[HMS])$`)

func (o Observation) Validate() (time.Time, error) {
	spec, ok := metricSpecs[o.Metric]
	if !ok {
		return time.Time{}, fmt.Errorf("unsupported metric %q", o.Metric)
	}
	if o.Unit != spec.unit {
		return time.Time{}, fmt.Errorf("metric %q requires unit %q", o.Metric, spec.unit)
	}
	if o.QualityStatus != "valid" && o.QualityStatus != "missing" &&
		o.QualityStatus != "invalid" && o.QualityStatus != "unsupported" {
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
	if o.SpatialContext == nil || nonEmptyString(o.SpatialContext["site_id"]) == "" ||
		nonEmptyString(o.SpatialContext["support"]) == "" {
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

func decodeObservations(data []byte) ([]Observation, error) {
	var observations []Observation
	if err := json.Unmarshal(data, &observations); err != nil {
		return nil, fmt.Errorf("decode observations: %w", err)
	}
	if len(observations) == 0 {
		return nil, fmt.Errorf("observation fixture is empty")
	}
	return observations, nil
}

func cloneObservation(observation Observation) (Observation, error) {
	data, err := json.Marshal(observation)
	if err != nil {
		return Observation{}, fmt.Errorf("encode observation for device: %w", err)
	}
	var copy Observation
	if err := json.Unmarshal(data, &copy); err != nil {
		return Observation{}, fmt.Errorf("copy observation for device: %w", err)
	}
	return copy, nil
}

func validateOrdered(observations []Observation) error {
	if len(observations) == 0 {
		return fmt.Errorf("observation sequence is empty")
	}
	var previous time.Time
	for i, observation := range observations {
		timestamp, err := observation.Validate()
		if err != nil {
			return fmt.Errorf("observation %d: %w", i, err)
		}
		if i > 0 && !timestamp.After(previous) {
			return fmt.Errorf("observation %d timestamp is not strictly after observation %d", i, i-1)
		}
		previous = timestamp
	}
	return nil
}
