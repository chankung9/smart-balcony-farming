package main

import (
	"fmt"
	"math"
	"time"

	waterbalance "container-water-balance-poc/model"
)

type SimulationConfig struct {
	Model              waterbalance.Config `json:"model"`
	Start              string              `json:"start"`
	DurationHours      int                 `json:"duration_hours"`
	StepMinutes        int                 `json:"step_minutes"`
	ETMMDay            float64             `json:"et_mm_day"`
	RainMMDay          float64             `json:"rain_mm_day"`
	MoistureThreshold  float64             `json:"moisture_threshold"`
	FlowRateLPerMinute float64             `json:"flow_rate_l_per_minute"`
	Safety             SafetyConfig        `json:"safety"`
	ProviderID         string              `json:"provider_id"`
	SiteID             string              `json:"site_id"`
	SpatialSupport     string              `json:"spatial_support"`
}

func (c SimulationConfig) WithDefaults() SimulationConfig {
	if c.DurationHours == 0 {
		c.DurationHours = 120
	}
	if c.StepMinutes == 0 {
		c.StepMinutes = 15
	}
	return c
}

func (c SimulationConfig) Validate() (LogicalClock, error) {
	clock, err := NewLogicalClock(c.Start, c.DurationHours, c.StepMinutes)
	if err != nil {
		return LogicalClock{}, err
	}
	if err := c.Model.Validate(); err != nil {
		return LogicalClock{}, fmt.Errorf("model configuration: %w", err)
	}
	for _, value := range []float64{c.ETMMDay, c.RainMMDay, c.MoistureThreshold, c.FlowRateLPerMinute} {
		if !finiteValue(value) {
			return LogicalClock{}, fmt.Errorf("simulation values must be finite")
		}
	}
	if c.ETMMDay < 0 || c.RainMMDay < 0 || c.MoistureThreshold < 0 || c.MoistureThreshold > 1 {
		return LogicalClock{}, fmt.Errorf("invalid environmental forcing or moisture threshold")
	}
	if c.FlowRateLPerMinute <= 0 || c.ProviderID == "" || c.SiteID == "" || c.SpatialSupport == "" {
		return LogicalClock{}, fmt.Errorf("pump rate and observation provenance are required")
	}
	if _, err := NewSafetyGuard(c.Safety, c.FlowRateLPerMinute); err != nil {
		return LogicalClock{}, err
	}
	return clock, nil
}

type PolicyUpdate struct {
	Step int
	Data []byte
}

type TelemetryRecord struct {
	Step                int                  `json:"step"`
	Timestamp           string               `json:"timestamp"`
	Observation         Observation          `json:"observation"`
	ActivePolicyVersion string               `json:"active_policy_version"`
	Decisions           []Decision           `json:"decisions"`
	Commands            []Command            `json:"commands"`
	RequestedWaterL     float64              `json:"requested_water_l"`
	Executions          []ExecutionResult    `json:"executions"`
	ActualDeliveredL    float64              `json:"actual_delivered_l"`
	SafetyRejections    []SafetyRejection    `json:"safety_rejections"`
	WaterBalance        waterbalance.Balance `json:"water_balance"`
}

type TelemetrySink interface {
	Publish(TelemetryRecord) error
}

type MemoryTelemetrySink struct {
	FailAt  map[int]string
	Records []TelemetryRecord
}

func (s *MemoryTelemetrySink) Publish(record TelemetryRecord) error {
	if message, fail := s.FailAt[record.Step]; fail {
		return fmt.Errorf("%s", message)
	}
	s.Records = append(s.Records, record)
	return nil
}

type SimulationOptions struct {
	PolicyData               []byte
	PolicyUpdates            []PolicyUpdate
	ObservationQualityByStep map[int]string
	ActuatorFailureAfterSec  map[int]int
	TelemetrySink            TelemetrySink
}

type FaultEvent struct {
	Step    int    `json:"step"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type IntervalRecord struct {
	Step                 int                  `json:"step"`
	Timestamp            string               `json:"timestamp"`
	Observation          Observation          `json:"observation"`
	ActivePolicyVersion  string               `json:"active_policy_version"`
	PolicyUpdateAccepted *bool                `json:"policy_update_accepted,omitempty"`
	PolicyUpdateError    string               `json:"policy_update_error,omitempty"`
	Decisions            []Decision           `json:"decisions"`
	Commands             []Command            `json:"commands"`
	RequestedWaterL      float64              `json:"requested_water_l"`
	Executions           []ExecutionResult    `json:"executions"`
	ActualDeliveredL     float64              `json:"actual_delivered_l"`
	SafetyRejections     []SafetyRejection    `json:"safety_rejections"`
	WaterBalance         waterbalance.Balance `json:"water_balance"`
	TelemetryStatus      string               `json:"telemetry_status"`
}

type RunSummary struct {
	IntervalCount              int      `json:"interval_count"`
	WateringEventCount         int      `json:"watering_event_count"`
	TimeBelowThresholdHours    float64  `json:"time_below_moisture_threshold_hours"`
	RequestedWaterL            float64  `json:"requested_water_l"`
	ActualDeliveredWaterL      float64  `json:"actual_delivered_water_l"`
	SafetyRejectionCount       int      `json:"safety_rejection_count"`
	FaultEventCount            int      `json:"fault_event_count"`
	TelemetryFailureCount      int      `json:"telemetry_failure_count"`
	ActivePolicyVersions       []string `json:"active_policy_versions"`
	MaximumAbsoluteResidualL   float64  `json:"maximum_absolute_residual_l"`
	MaximumAbsoluteCumulativeL float64  `json:"maximum_absolute_cumulative_residual_l"`
	FinalSoilWaterContent      float64  `json:"final_soil_water_content"`
}

type SimulationResult struct {
	Mode    string           `json:"mode"`
	Config  SimulationConfig `json:"simulation_config"`
	Summary RunSummary       `json:"summary"`
	Records []IntervalRecord `json:"records"`
	Faults  []FaultEvent     `json:"fault_events"`
}

func RunSimulation(config SimulationConfig, mode string, options SimulationOptions) (SimulationResult, error) {
	config = config.WithDefaults()
	result := SimulationResult{Mode: mode, Config: config, Records: []IntervalRecord{}, Faults: []FaultEvent{}}
	clock, err := config.Validate()
	if err != nil {
		return result, err
	}
	if mode != "baseline" && mode != "closed_loop" {
		return result, fmt.Errorf("unsupported simulation mode %q", mode)
	}
	var node *AutonomousNode
	if mode == "closed_loop" {
		policy, err := NewPolicyEngine(options.PolicyData)
		if err != nil {
			return result, fmt.Errorf("initialize policy: %w", err)
		}
		safety, err := NewSafetyGuard(config.Safety, config.FlowRateLPerMinute)
		if err != nil {
			return result, err
		}
		pump, err := NewVirtualWaterPump(config.FlowRateLPerMinute, options.ActuatorFailureAfterSec)
		if err != nil {
			return result, err
		}
		node, err = NewAutonomousNode(policy, safety, pump)
		if err != nil {
			return result, err
		}
	} else if len(options.PolicyUpdates) > 0 {
		return result, fmt.Errorf("baseline simulation cannot apply policy updates")
	}
	if options.TelemetrySink == nil {
		options.TelemetrySink = &MemoryTelemetrySink{}
	}
	updates, err := indexPolicyUpdates(options.PolicyUpdates, clock.Steps)
	if err != nil {
		return result, err
	}
	for step := range options.ActuatorFailureAfterSec {
		if step >= clock.Steps {
			return result, fmt.Errorf("actuator failure step %d is outside the simulation", step)
		}
	}
	for step := range options.ObservationQualityByStep {
		if step < 0 || step >= clock.Steps {
			return result, fmt.Errorf("observation override step %d is outside the simulation", step)
		}
	}
	provider := GoObservationProvider{
		ProviderID: config.ProviderID, SiteID: config.SiteID, Support: config.SpatialSupport,
	}
	storage := config.Model.InitialVWC * config.Model.VolumeL
	for step := 0; step < clock.Steps; step++ {
		now := time.Duration(step) * clock.Interval
		timestamp, err := clock.Timestamp(step)
		if err != nil {
			return result, err
		}
		record := IntervalRecord{
			Step: step, Timestamp: timestamp, Decisions: []Decision{},
			Commands: []Command{}, Executions: []ExecutionResult{},
			SafetyRejections: []SafetyRejection{}, TelemetryStatus: "pending",
		}
		if node != nil {
			for _, update := range updates[step] {
				accepted, updateErr := node.ApplyPolicyUpdate(update.Data)
				record.PolicyUpdateAccepted = boolPointer(accepted)
				if updateErr != nil {
					record.PolicyUpdateError = updateErr.Error()
					result.Faults = append(result.Faults, FaultEvent{
						Step: step, Kind: "policy_update_rejected", Message: updateErr.Error(),
					})
				}
			}
		}
		quality := options.ObservationQualityByStep[step]
		observation, err := provider.Observe("soil_water_content", storage/config.Model.VolumeL, quality, timestamp, clock.Resolution())
		if err != nil {
			return result, fmt.Errorf("observe step %d: %w", step, err)
		}
		record.Observation = observation
		if observation.QualityStatus != "valid" {
			result.Faults = append(result.Faults, FaultEvent{
				Step: step, Kind: "observation_" + observation.QualityStatus,
				Message: "soil_water_content was unavailable for policy evaluation",
			})
		}
		var nodeResult NodeIntervalResult
		if node != nil {
			nodeResult = node.Process(step, now, clock.Interval, observation)
			record.ActivePolicyVersion = nodeResult.ActivePolicy
			record.Decisions = nodeResult.Decisions
			record.Commands = nodeResult.Commands
			record.Executions = nodeResult.Executions
			record.SafetyRejections = nodeResult.SafetyRejections
			for _, execution := range record.Executions {
				if execution.Status == "failed" {
					result.Faults = append(result.Faults, FaultEvent{
						Step: step, Kind: "actuator_failure", Message: execution.Error,
					})
				}
				record.ActualDeliveredL += execution.DeliveredWaterL
			}
			for _, command := range record.Commands {
				record.RequestedWaterL += float64(command.DurationSecond) * config.FlowRateLPerMinute / 60
			}
		}
		balance, err := waterbalance.Step(config.Model, storage, waterbalance.Flux{
			IrrigationL: record.ActualDeliveredL,
			RainMM:      config.RainMMDay * float64(config.StepMinutes) / 1440,
			ETMM:        config.ETMMDay * float64(config.StepMinutes) / 1440,
		})
		if err != nil {
			return result, fmt.Errorf("environmental model failed at step %d: %w", step, err)
		}
		storage = balance.StorageL
		record.WaterBalance = balance
		telemetry := TelemetryRecord{
			Step: step, Timestamp: timestamp, Observation: observation,
			ActivePolicyVersion: record.ActivePolicyVersion, Decisions: record.Decisions,
			Commands: record.Commands, RequestedWaterL: record.RequestedWaterL,
			Executions: record.Executions, ActualDeliveredL: record.ActualDeliveredL,
			SafetyRejections: record.SafetyRejections, WaterBalance: balance,
		}
		if err := options.TelemetrySink.Publish(telemetry); err != nil {
			record.TelemetryStatus = "failed"
			result.Faults = append(result.Faults, FaultEvent{
				Step: step, Kind: "telemetry_failure", Message: err.Error(),
			})
		} else {
			record.TelemetryStatus = "recorded"
		}
		result.Records = append(result.Records, record)
	}
	result.Summary = summarize(config, result.Records, result.Faults)
	return result, nil
}

func indexPolicyUpdates(updates []PolicyUpdate, steps int) (map[int][]PolicyUpdate, error) {
	indexed := map[int][]PolicyUpdate{}
	previousStep := -1
	for _, update := range updates {
		if update.Step < 0 || update.Step >= steps || update.Step < previousStep || len(update.Data) == 0 {
			return nil, fmt.Errorf("policy updates must be ordered, in range, and contain policy data")
		}
		indexed[update.Step] = append(indexed[update.Step], update)
		previousStep = update.Step
	}
	return indexed, nil
}

func summarize(config SimulationConfig, records []IntervalRecord, faults []FaultEvent) RunSummary {
	summary := RunSummary{
		IntervalCount: len(records), FaultEventCount: len(faults),
		ActivePolicyVersions: []string{},
	}
	seenVersions := map[string]bool{}
	cumulativeResidual := 0.0
	for _, record := range records {
		if record.Observation.QualityStatus == "valid" && record.Observation.Value != nil &&
			*record.Observation.Value < config.MoistureThreshold {
			summary.TimeBelowThresholdHours += float64(config.StepMinutes) / 60
		}
		if record.ActivePolicyVersion != "" && !seenVersions[record.ActivePolicyVersion] {
			summary.ActivePolicyVersions = append(summary.ActivePolicyVersions, record.ActivePolicyVersion)
			seenVersions[record.ActivePolicyVersion] = true
		}
		summary.RequestedWaterL += record.RequestedWaterL
		summary.ActualDeliveredWaterL += record.ActualDeliveredL
		summary.SafetyRejectionCount += len(record.SafetyRejections)
		for _, execution := range record.Executions {
			if execution.DeliveredWaterL > 0 {
				summary.WateringEventCount++
			}
		}
		summary.TelemetryFailureCount += boolToInt(record.TelemetryStatus == "failed")
		absoluteResidual := math.Abs(record.WaterBalance.ResidualL)
		if absoluteResidual > summary.MaximumAbsoluteResidualL {
			summary.MaximumAbsoluteResidualL = absoluteResidual
		}
		cumulativeResidual += record.WaterBalance.ResidualL
		if math.Abs(cumulativeResidual) > summary.MaximumAbsoluteCumulativeL {
			summary.MaximumAbsoluteCumulativeL = math.Abs(cumulativeResidual)
		}
		summary.FinalSoilWaterContent = record.WaterBalance.VWC
	}
	return summary
}

func boolPointer(value bool) *bool { return &value }

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
