package contracts

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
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
	Events       []DeviceEvent `json:"events,omitempty"`
	SentAt       time.Time     `json:"sent_at"`
}

type DeviceEvent struct {
	EventType  string         `json:"event_type"`
	OccurredAt time.Time      `json:"occurred_at"`
	Payload    map[string]any `json:"payload"`
}

type GroupedTelemetry struct {
	Messages []Message `json:"messages"`
}

type MessageAcknowledgement struct {
	MessageID string `json:"message_id"`
	Sequence  int64  `json:"sequence"`
	Status    string `json:"status"`
	Code      string `json:"code,omitempty"`
}

type GroupedAcknowledgement struct {
	Messages []MessageAcknowledgement `json:"messages"`
}

type Policy struct {
	PolicyID   string             `json:"policy_id"`
	Version    string             `json:"version"`
	Parameters map[string]float64 `json:"parameters"`
	Rules      []PolicyRule       `json:"rules"`
}

type PolicyRule struct {
	ID        string          `json:"id"`
	Condition PolicyCondition `json:"condition"`
	Actions   []PolicyAction  `json:"actions"`
}

type PolicyCondition struct {
	Metric    string `json:"metric"`
	Operator  string `json:"operator"`
	Parameter string `json:"parameter"`
}

type PolicyAction struct {
	Actuator          string `json:"actuator"`
	DurationParameter string `json:"duration_parameter"`
}

type SafetyConfiguration struct {
	MaxPumpDurationSeconds int     `json:"max_pump_duration_seconds"`
	MaxDailyDeliveredL     float64 `json:"max_daily_delivered_l"`
	MinimumCooldownMinutes int     `json:"minimum_cooldown_minutes"`
}

type WaterBalanceConfiguration struct {
	VolumeL       float64 `json:"volume_l"`
	AreaM2        float64 `json:"area_m2"`
	CapacityVWC   float64 `json:"capacity_vwc"`
	SaturationVWC float64 `json:"saturation_vwc"`
	InitialVWC    float64 `json:"initial_vwc"`
}

type NodeConfiguration struct {
	Model              WaterBalanceConfiguration `json:"model"`
	StepMinutes        int                       `json:"step_minutes"`
	ETMMDay            float64                   `json:"et_mm_day"`
	RainMMDay          float64                   `json:"rain_mm_day"`
	FlowRateLPerMinute float64                   `json:"flow_rate_l_per_minute"`
	Safety             SafetyConfiguration       `json:"safety"`
	ProviderID         string                    `json:"provider_id"`
	SiteID             string                    `json:"site_id"`
	SpatialSupport     string                    `json:"spatial_support"`
}

type DesiredState struct {
	Revision             int64             `json:"revision"`
	PolicyVersion        int64             `json:"policy_version"`
	ConfigurationVersion int64             `json:"configuration_version"`
	Policy               Policy            `json:"policy"`
	Configuration        NodeConfiguration `json:"configuration"`
}

type ReportedState struct {
	DesiredRevision      int64     `json:"desired_revision"`
	PolicyVersion        int64     `json:"policy_version"`
	ConfigurationVersion int64     `json:"configuration_version"`
	ActivePolicyVersion  string    `json:"active_policy_version"`
	ActiveConfiguration  string    `json:"active_configuration"`
	ReportedAt           time.Time `json:"reported_at"`
	Status               string    `json:"status"`
}

type ManagedDevice struct {
	Device
	LastSeenAt           *time.Time `json:"last_seen_at,omitempty"`
	SecondsSinceLastSeen *int64     `json:"seconds_since_last_seen,omitempty"`
	FreshnessAssessment  string     `json:"freshness_assessment"`
}

type ObservationHistoryItem struct {
	ID          string      `json:"id"`
	Observation Observation `json:"observation"`
	IngestedAt  time.Time   `json:"ingested_at"`
}

type EventHistoryItem struct {
	ID         string         `json:"id"`
	EventType  string         `json:"event_type"`
	OccurredAt time.Time      `json:"occurred_at"`
	IngestedAt time.Time      `json:"ingested_at"`
	Payload    map[string]any `json:"payload"`
}

type DesiredStateHistoryItem struct {
	DesiredState
	CreatedAt time.Time `json:"created_at"`
}

type Reconciliation struct {
	Status   string         `json:"status"`
	Desired  *DesiredState  `json:"desired,omitempty"`
	Reported *ReportedState `json:"reported,omitempty"`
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

func (m Message) Validate() error {
	id, err := uuid.Parse(m.MessageID)
	if err != nil || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
		return fmt.Errorf("message_id must be an RFC 4122 UUIDv4")
	}
	deviceID, err := uuid.Parse(m.DeviceID)
	if err != nil || deviceID.Version() != 4 || deviceID.Variant() != uuid.RFC4122 {
		return fmt.Errorf("device_id must be an RFC 4122 UUIDv4")
	}
	if m.Sequence < 1 {
		return fmt.Errorf("sequence must be positive")
	}
	if m.SentAt.IsZero() {
		return fmt.Errorf("sent_at is required")
	}
	switch m.Type {
	case "telemetry", "device_event", "mixed":
	default:
		return fmt.Errorf("unsupported message type %q", m.Type)
	}
	if len(m.Observations) > 256 || len(m.Events) > 256 || len(m.Observations)+len(m.Events) == 0 {
		return fmt.Errorf("message must contain between 1 and 256 observations or events")
	}
	if m.Type == "telemetry" && len(m.Observations) == 0 ||
		m.Type == "device_event" && len(m.Events) == 0 ||
		m.Type == "mixed" && (len(m.Observations) == 0 || len(m.Events) == 0) {
		return fmt.Errorf("message contents do not match its type")
	}
	for i := range m.Observations {
		if _, err := m.Observations[i].Validate(); err != nil {
			return fmt.Errorf("observation %d: %w", i, err)
		}
	}
	for i, event := range m.Events {
		if strings.TrimSpace(event.EventType) == "" || len(event.EventType) > 128 {
			return fmt.Errorf("event %d has an invalid event_type", i)
		}
		if event.OccurredAt.IsZero() {
			return fmt.Errorf("event %d has no occurred_at timestamp", i)
		}
		if event.Payload == nil {
			return fmt.Errorf("event %d payload is required", i)
		}
	}
	return nil
}

func (p Policy) Validate() error {
	if strings.TrimSpace(p.PolicyID) == "" || strings.TrimSpace(p.Version) == "" ||
		len(p.Parameters) == 0 || len(p.Rules) == 0 {
		return fmt.Errorf("policy_id, version, parameters, and rules are required")
	}
	for name, value := range p.Parameters {
		if strings.TrimSpace(name) == "" || math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("policy parameter names and values must be finite")
		}
	}
	ids := make(map[string]bool, len(p.Rules))
	for _, rule := range p.Rules {
		if strings.TrimSpace(rule.ID) == "" || ids[rule.ID] || rule.Condition.Metric != "soil_water_content" {
			return fmt.Errorf("policy rule IDs must be unique and use soil_water_content")
		}
		ids[rule.ID] = true
		switch rule.Condition.Operator {
		case "<", "<=", "==", "!=", ">=", ">":
		default:
			return fmt.Errorf("policy comparison operator is unsupported")
		}
		threshold, ok := p.Parameters[rule.Condition.Parameter]
		if !ok || threshold < 0 || threshold > 1 || len(rule.Actions) == 0 {
			return fmt.Errorf("policy condition threshold or actions are invalid")
		}
		for _, action := range rule.Actions {
			duration, ok := p.Parameters[action.DurationParameter]
			if action.Actuator != "water_pump" || !ok || duration <= 0 ||
				duration > 86400 || math.Trunc(duration) != duration {
				return fmt.Errorf("policy action is invalid")
			}
		}
	}
	return nil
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
