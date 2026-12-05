package main

import (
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

var observationResolutionPattern = regexp.MustCompile(`^P(?:[1-9][0-9]*D|T[1-9][0-9]*[HMS])$`)

func (o Observation) Validate() error {
	metricUnits := map[string]string{
		"soil_water_content":             "m3/m3",
		"irrigation_depth":               "mm",
		"evapotranspiration":             "mm",
		"transpiration_deficit_fraction": "1",
		"biomass":                        "t/ha",
		"dry_yield":                      "t/ha",
	}
	unit, supportedMetric := metricUnits[o.Metric]
	if !supportedMetric {
		return fmt.Errorf("unsupported observation-contract metric %q", o.Metric)
	}
	if unit != o.Unit {
		return fmt.Errorf("metric %q requires unit %q", o.Metric, unit)
	}
	switch o.QualityStatus {
	case "valid", "missing", "invalid", "unsupported":
	default:
		return fmt.Errorf("invalid observation quality %q", o.QualityStatus)
	}
	if o.QualityStatus == "valid" {
		if o.Value == nil || math.IsNaN(*o.Value) || math.IsInf(*o.Value, 0) || *o.Value < 0 {
			return fmt.Errorf("valid observation requires a finite nonnegative value")
		}
		switch o.Metric {
		case "soil_water_content", "transpiration_deficit_fraction":
			if *o.Value > 1 {
				return fmt.Errorf("metric %q is above its contract range", o.Metric)
			}
		}
	} else if o.Value != nil {
		return fmt.Errorf("%s observation must have a null value", o.QualityStatus)
	}
	switch o.SourceType {
	case "simulation", "mock", "sensor", "external_api":
	default:
		return fmt.Errorf("invalid observation source type %q", o.SourceType)
	}
	if strings.TrimSpace(o.ProviderID) == "" {
		return fmt.Errorf("provider_id is required")
	}
	if !observationResolutionPattern.MatchString(o.TemporalResolution) {
		return fmt.Errorf("invalid temporal resolution %q", o.TemporalResolution)
	}
	if nonEmptyObservationString(o.SpatialContext["site_id"]) == "" ||
		nonEmptyObservationString(o.SpatialContext["support"]) == "" {
		return fmt.Errorf("spatial_context requires site_id and support")
	}
	if _, err := time.Parse(time.RFC3339Nano, o.Timestamp); err != nil {
		return fmt.Errorf("invalid observation timestamp: %w", err)
	}
	return nil
}

func nonEmptyObservationString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

type GoObservationProvider struct {
	ProviderID string
	SiteID     string
	Support    string
}

func (p GoObservationProvider) Observe(metric string, soilWaterContent float64, quality, timestamp, resolution string) (Observation, error) {
	unitByMetric := map[string]string{
		"soil_water_content":             "m3/m3",
		"irrigation_depth":               "mm",
		"evapotranspiration":             "mm",
		"transpiration_deficit_fraction": "1",
		"biomass":                        "t/ha",
		"dry_yield":                      "t/ha",
	}
	unit, ok := unitByMetric[metric]
	if !ok {
		return Observation{}, fmt.Errorf("metric %q is outside the observation contract", metric)
	}
	observation := Observation{
		Metric:             metric,
		Unit:               unit,
		Timestamp:          timestamp,
		ProviderID:         p.ProviderID,
		SourceType:         "simulation",
		QualityStatus:      quality,
		SpatialContext:     map[string]any{"site_id": p.SiteID, "support": p.Support},
		TemporalResolution: resolution,
	}
	if quality == "" {
		if metric == "soil_water_content" && finiteValue(soilWaterContent) && soilWaterContent >= 0 && soilWaterContent <= 1 {
			observation.QualityStatus = "valid"
			value := soilWaterContent
			observation.Value = &value
		} else if metric == "soil_water_content" {
			observation.QualityStatus = "invalid"
		} else {
			observation.QualityStatus = "unsupported"
		}
	} else if quality == "valid" {
		value := soilWaterContent
		observation.Value = &value
	}
	if err := observation.Validate(); err != nil {
		return Observation{}, err
	}
	return observation, nil
}

func finiteValue(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
