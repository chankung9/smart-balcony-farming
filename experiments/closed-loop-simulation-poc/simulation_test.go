package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	waterbalance "container-water-balance-poc/model"
)

func testConfig() SimulationConfig {
	return SimulationConfig{
		Model:              waterbalance.Config{VolumeL: 10, AreaM2: .05, CapacityVWC: .45, SaturationVWC: .65, InitialVWC: .4},
		Start:              "2026-01-01T00:00:00+07:00",
		DurationHours:      120,
		StepMinutes:        15,
		ETMMDay:            6,
		MoistureThreshold:  .3,
		FlowRateLPerMinute: .6,
		Safety:             SafetyConfig{MaxPumpDurationSeconds: 120, MaxDailyDeliveredL: 1.2, MinimumCooldownMinutes: 60},
		ProviderID:         "test-water-balance",
		SiteID:             "test-site",
		SpatialSupport:     "whole_container_soil_volume",
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func dryConfig() SimulationConfig {
	config := testConfig()
	config.DurationHours = 2
	config.Model.InitialVWC = .2
	return config
}

func TestAcceptanceScenarios(t *testing.T) {
	policy := fixture(t, "policy.json")
	policyV2 := fixture(t, "policy-v2.json")

	t.Run("S01_NormalDrying", func(t *testing.T) {
		config := testConfig()
		result, err := RunSimulation(config, "baseline", SimulationOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if result.Summary.IntervalCount != 480 || result.Summary.WateringEventCount != 0 {
			t.Fatalf("unexpected baseline summary: %+v", result.Summary)
		}
		if result.Records[0].WaterBalance.VWC <= result.Records[len(result.Records)-1].WaterBalance.VWC {
			t.Fatal("baseline moisture did not dry")
		}
		assertConservation(t, result)
	})

	t.Run("S02_AutomaticWatering", func(t *testing.T) {
		result, err := RunSimulation(testConfig(), "closed_loop", SimulationOptions{PolicyData: policy})
		if err != nil {
			t.Fatal(err)
		}
		if result.Summary.WateringEventCount == 0 || result.Summary.ActualDeliveredWaterL <= 0 {
			t.Fatalf("dry condition did not water: %+v", result.Summary)
		}
		foundCurrentIntervalFeedback := false
		for _, record := range result.Records {
			if record.ActualDeliveredL > 0 {
				if record.WaterBalance.IrrigationL != record.ActualDeliveredL {
					t.Fatalf("actual irrigation was not applied in interval %d", record.Step)
				}
				foundCurrentIntervalFeedback = true
			}
		}
		if !foundCurrentIntervalFeedback {
			t.Fatal("no current-interval irrigation feedback found")
		}
		assertConservation(t, result)
	})

	t.Run("S03_SufficientMoisture", func(t *testing.T) {
		config := testConfig()
		config.DurationHours = 1
		result, err := RunSimulation(config, "closed_loop", SimulationOptions{PolicyData: policy})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Records[0].Executions) != 0 || result.Records[0].Decisions[0].Outcome != "not_triggered" {
			t.Fatalf("sufficient moisture triggered watering: %+v", result.Records[0])
		}
	})

	t.Run("S04_InvalidOrMissingObservation", func(t *testing.T) {
		qualities := map[int]string{0: "missing", 1: "invalid", 2: "unsupported"}
		result, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
			PolicyData: policy, ObservationQualityByStep: qualities,
		})
		if err != nil {
			t.Fatal(err)
		}
		for step, quality := range qualities {
			record := result.Records[step]
			if record.Observation.QualityStatus != quality || len(record.Commands) != 0 || len(record.Executions) != 0 {
				t.Fatalf("unsafe dependent action for %s observation: %+v", quality, record)
			}
			want := "skipped"
			if quality == "unsupported" {
				want = "rejected"
			}
			if record.Decisions[0].Outcome != want {
				t.Fatalf("quality %s produced outcome %q, want %q", quality, record.Decisions[0].Outcome, want)
			}
		}
		if len(result.Faults) != len(qualities) {
			t.Fatalf("observation faults were not recorded: %+v", result.Faults)
		}
	})

	t.Run("S05_SafetyLimitEnforcement", func(t *testing.T) {
		config := dryConfig()
		longPolicy := policyWithDuration(t, 180)
		result, err := RunSimulation(config, "closed_loop", SimulationOptions{PolicyData: longPolicy})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Records[0].SafetyRejections) != 1 || len(result.Records[0].Executions) != 0 {
			t.Fatalf("overlong command was not rejected: %+v", result.Records[0])
		}
		testSafetyLimits(t)
	})

	t.Run("S06_ActuatorFailureAndActualDelivery", func(t *testing.T) {
		result, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
			PolicyData: policy, ActuatorFailureAfterSec: map[int]int{0: 30},
		})
		if err != nil {
			t.Fatal(err)
		}
		execution := result.Records[0].Executions[0]
		if execution.Status != "failed" || execution.RequestedDurationSecond != 120 ||
			execution.ActualDurationSecond != 30 || !closeEnough(execution.DeliveredWaterL, .3) {
			t.Fatalf("unexpected partial actuator result: %+v", execution)
		}
		if result.Records[0].WaterBalance.IrrigationL != execution.DeliveredWaterL {
			t.Fatal("requested rather than actual delivery was applied")
		}
	})

	t.Run("S07_PolicyVersionChange", func(t *testing.T) {
		config := dryConfig()
		config.Model.InitialVWC = .31
		config.DurationHours = 1
		result, err := RunSimulation(config, "closed_loop", SimulationOptions{
			PolicyData:    policy,
			PolicyUpdates: []PolicyUpdate{{Step: 1, Data: policyV2}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Records[0].ActivePolicyVersion != "1.0.0" ||
			result.Records[1].ActivePolicyVersion != "2.0.0" ||
			result.Records[1].PolicyUpdateAccepted == nil || !*result.Records[1].PolicyUpdateAccepted {
			t.Fatalf("policy activation was not reported: %+v", result.Records[:2])
		}
	})

	t.Run("S08_TelemetryFailureContinuesAutonomously", func(t *testing.T) {
		sink := &MemoryTelemetrySink{FailAt: map[int]string{0: "injected export failure"}}
		result, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
			PolicyData: policy, TelemetrySink: sink,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Summary.IntervalCount != 8 || result.Summary.TelemetryFailureCount != 1 ||
			result.Records[0].TelemetryStatus != "failed" || result.Records[1].TelemetryStatus != "recorded" {
			t.Fatalf("telemetry failure was not isolated: %+v", result.Summary)
		}
		if result.Records[0].ActualDeliveredL <= 0 || result.Records[1].ActivePolicyVersion != "1.0.0" {
			t.Fatal("node stopped autonomous execution after telemetry failure")
		}
		if len(sink.Records) != 7 {
			t.Fatalf("successful telemetry count %d, want 7", len(sink.Records))
		}
	})
}

func TestLogicalClockAndDefaultFiveDayGrid(t *testing.T) {
	clock, err := NewLogicalClock("2026-01-01T00:00:00+07:00", 120, 15)
	if err != nil {
		t.Fatal(err)
	}
	if clock.Steps != 480 || clock.Interval != 15*time.Minute || clock.Resolution() != "PT15M" {
		t.Fatalf("unexpected logical clock: %+v", clock)
	}
	first, _ := clock.Timestamp(0)
	second, _ := clock.Timestamp(1)
	if first != "2026-01-01T00:00:00+07:00" || second != "2026-01-01T00:15:00+07:00" {
		t.Fatalf("unexpected timestamps: %s %s", first, second)
	}
	if _, err := NewLogicalClock("2026-01-01", 120, 15); err == nil {
		t.Fatal("accepted a start without a timezone")
	}
}

func TestSimulationConfigurationDefaults(t *testing.T) {
	config := testConfig()
	config.DurationHours = 0
	config.StepMinutes = 0
	defaulted := config.WithDefaults()
	if defaulted.DurationHours != 120 || defaulted.StepMinutes != 15 {
		t.Fatalf("unexpected defaults: %+v", defaulted)
	}
	clock, err := defaulted.Validate()
	if err != nil || clock.Steps != 480 {
		t.Fatalf("default configuration does not produce 480 steps: %+v, %v", clock, err)
	}
}

func TestObservationContractQualityAndIdentityMapping(t *testing.T) {
	provider := GoObservationProvider{ProviderID: "test-provider", SiteID: "site", Support: "whole_container_soil_volume"}
	observation, err := provider.Observe("soil_water_content", 0, "", "2026-01-01T00:00:00+07:00", "PT15M")
	if err != nil || observation.Value == nil || *observation.Value != 0 || observation.QualityStatus != "valid" {
		t.Fatalf("valid zero was not preserved: %+v, %v", observation, err)
	}
	for _, quality := range []string{"missing", "invalid", "unsupported"} {
		unavailable, err := provider.Observe("soil_water_content", 0, quality, observation.Timestamp, "PT15M")
		if err != nil || unavailable.Value != nil || unavailable.QualityStatus != quality {
			t.Fatalf("quality %s was not retained: %+v, %v", quality, unavailable, err)
		}
	}
	unsupportedMetric, err := provider.Observe("biomass", 0, "", observation.Timestamp, "PT15M")
	if err != nil || unsupportedMetric.QualityStatus != "unsupported" || unsupportedMetric.Unit != "t/ha" {
		t.Fatalf("unsupported provider metric did not use the contract: %+v, %v", unsupportedMetric, err)
	}
	if observation.ProviderID != "test-provider" || observation.SourceType != "simulation" ||
		observation.TemporalResolution != "PT15M" || observation.SpatialContext["support"] != "whole_container_soil_volume" {
		t.Fatalf("observation metadata was lost: %+v", observation)
	}
}

func TestPolicyValidationOrderedActionsAndRejectedUpdateRetention(t *testing.T) {
	engine, err := NewPolicyEngine(fixture(t, "policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	bad := []byte(`{"policy_id":"bad","version":"9","parameters":{"t":0.5,"s":10},"rules":[{"id":"bad","condition":{"metric":"soil_water_content","operator":"<","parameter":"t"},"actions":[{"actuator":"arbitrary","duration_parameter":"s"}]}]}`)
	if err := engine.Activate(bad); err == nil {
		t.Fatal("unsupported policy was accepted")
	}
	if engine.ActiveVersion() != "1.0.0" {
		t.Fatalf("rejected update replaced active version: %s", engine.ActiveVersion())
	}
	ordered := []byte(`{"policy_id":"ordered","version":"1","parameters":{"t":0.5,"short":5,"long":10},"rules":[{"id":"r","condition":{"metric":"soil_water_content","operator":"<","parameter":"t"},"actions":[{"actuator":"water_pump","duration_parameter":"short"},{"actuator":"water_pump","duration_parameter":"long"}]}]}`)
	engine, err = NewPolicyEngine(ordered)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0.0
	observation := Observation{Metric: "soil_water_content", Value: &zero, Unit: "m3/m3", Timestamp: "2026-01-01T00:00:00Z", ProviderID: "p", SourceType: "simulation", QualityStatus: "valid", SpatialContext: map[string]any{"site_id": "s", "support": "whole_container_soil_volume"}, TemporalResolution: "PT15M"}
	_, commands := engine.Evaluate(observation)
	if len(commands) != 2 || commands[0].DurationSecond != 5 || commands[1].DurationSecond != 10 {
		t.Fatalf("policy actions did not retain declared order: %+v", commands)
	}
	observation.Metric = "biomass"
	decisions, commands := engine.Evaluate(observation)
	if len(commands) != 0 || decisions[0].Outcome != "rejected" {
		t.Fatal("policy evaluated a value for the wrong metric")
	}
}

func TestRepeatedRunsAreByteDeterministic(t *testing.T) {
	config := testConfig()
	options := SimulationOptions{PolicyData: fixture(t, "policy.json")}
	first, err := RunSimulation(config, "closed_loop", options)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RunSimulation(config, "closed_loop", options)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstJSON, secondJSON) || !reflect.DeepEqual(first, second) {
		t.Fatal("identical inputs produced different serialized output")
	}
}

func TestRejectedPolicyUpdateIsRecordedAndKeepsActivePolicy(t *testing.T) {
	badPolicy := []byte(`{"policy_id":"bad","version":"3.0","parameters":{"threshold":0.5,"duration":60},"rules":[{"id":"bad","condition":{"metric":"soil_water_content","operator":"<","parameter":"threshold"},"actions":[{"actuator":"script","duration_parameter":"duration"}]}]}`)
	result, err := RunSimulation(dryConfig(), "closed_loop", SimulationOptions{
		PolicyData: fixture(t, "policy.json"), PolicyUpdates: []PolicyUpdate{{Step: 0, Data: badPolicy}},
	})
	if err != nil {
		t.Fatal(err)
	}
	record := result.Records[0]
	if record.PolicyUpdateAccepted == nil || *record.PolicyUpdateAccepted ||
		record.ActivePolicyVersion != "1.0.0" || record.PolicyUpdateError == "" {
		t.Fatalf("invalid update was not isolated and reported: %+v", record)
	}
}

func TestDefaultExperimentUsesIdenticalBaselineForcing(t *testing.T) {
	experiment, policy, updates, err := loadExperiment(".")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := RunSimulation(experiment.Simulation, "baseline", SimulationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := RunSimulation(experiment.Simulation, "closed_loop", SimulationOptions{PolicyData: policy, PolicyUpdates: updates})
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Summary.IntervalCount != 480 || closed.Summary.IntervalCount != 480 ||
		baseline.Records[0].WaterBalance.StartL != closed.Records[0].WaterBalance.StartL {
		t.Fatalf("baseline and closed-loop setup differs: baseline=%+v closed=%+v", baseline.Summary, closed.Summary)
	}
	expectedRainL := experiment.Simulation.RainMMDay * float64(experiment.Simulation.StepMinutes) / 1440 * experiment.Simulation.Model.AreaM2
	expectedETL := experiment.Simulation.ETMMDay * float64(experiment.Simulation.StepMinutes) / 1440 * experiment.Simulation.Model.AreaM2
	for step := range baseline.Records {
		base := baseline.Records[step]
		closedRecord := closed.Records[step]
		if base.Timestamp != closedRecord.Timestamp ||
			!closeEnough(base.WaterBalance.RainL, expectedRainL) ||
			!closeEnough(closedRecord.WaterBalance.RainL, expectedRainL) ||
			!closeEnough(base.WaterBalance.ETL+base.WaterBalance.UnmetETL, expectedETL) ||
			!closeEnough(closedRecord.WaterBalance.ETL+closedRecord.WaterBalance.UnmetETL, expectedETL) {
			t.Fatalf("baseline and closed-loop forcing differs at interval %d", step)
		}
	}
	assertConservation(t, baseline)
	assertConservation(t, closed)
}

func policyWithDuration(t *testing.T, seconds int) []byte {
	t.Helper()
	var policy Policy
	if err := json.Unmarshal(fixture(t, "policy.json"), &policy); err != nil {
		t.Fatal(err)
	}
	policy.Parameters["pump_duration_seconds"] = float64(seconds)
	data, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testSafetyLimits(t *testing.T) {
	t.Helper()
	config := SafetyConfig{MaxPumpDurationSeconds: 60, MaxDailyDeliveredL: .5, MinimumCooldownMinutes: 10}
	guard, err := NewSafetyGuard(config, .6)
	if err != nil {
		t.Fatal(err)
	}
	observation := Observation{
		Metric: "soil_water_content", Value: floatPointer(.2), Unit: "m3/m3",
		Timestamp: "2026-01-01T00:00:00Z", ProviderID: "p", SourceType: "simulation",
		QualityStatus: "valid", SpatialContext: map[string]any{"site_id": "s", "support": "whole_container_soil_volume"},
		TemporalResolution: "PT15M",
	}
	now := time.Duration(0)
	for _, test := range []struct {
		name     string
		obs      Observation
		command  Command
		interval time.Duration
		wantErr  bool
	}{
		{"maximum duration", observation, Command{Actuator: "water_pump", DurationSecond: 61}, 15 * time.Minute, true},
		{"interval maximum", observation, Command{Actuator: "water_pump", DurationSecond: 60}, 59 * time.Second, true},
		{"required observation", Observation{Metric: "soil_water_content", Unit: "m3/m3", QualityStatus: "missing"}, Command{Actuator: "water_pump", DurationSecond: 30}, 15 * time.Minute, true},
		{"daily water maximum", observation, Command{Actuator: "water_pump", DurationSecond: 60}, 15 * time.Minute, true},
		{"initial safe action", observation, Command{Actuator: "water_pump", DurationSecond: 30}, 15 * time.Minute, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			gotErr := guard.Validate(test.obs, test.command, now, test.interval)
			if (gotErr != nil) != test.wantErr {
				t.Fatalf("error=%v, wantErr=%v", gotErr, test.wantErr)
			}
		})
	}
	guard.RecordDelivery(0, 30, .3)
	if err := guard.Validate(observation, Command{Actuator: "water_pump", DurationSecond: 30}, 5*time.Minute, 15*time.Minute); err == nil {
		t.Fatal("cooldown violation accepted")
	}
	if err := guard.Validate(observation, Command{Actuator: "water_pump", DurationSecond: 30}, 24*time.Hour, 15*time.Minute); err != nil {
		t.Fatalf("daily budget did not reset at logical day boundary: %v", err)
	}
	maxInt := int(^uint(0) >> 1)
	if _, err := NewSafetyGuard(SafetyConfig{
		MaxPumpDurationSeconds: 60, MaxDailyDeliveredL: 1, MinimumCooldownMinutes: maxInt,
	}, .6); err == nil {
		t.Fatal("overflowing cooldown configuration accepted")
	}
}

func assertConservation(t *testing.T, result SimulationResult) {
	t.Helper()
	for _, record := range result.Records {
		if record.WaterBalance.ResidualL > 1e-10 || record.WaterBalance.ResidualL < -1e-10 {
			t.Fatalf("water balance residual exceeded tolerance at step %d: %.15g L", record.Step, record.WaterBalance.ResidualL)
		}
	}
	if result.Summary.MaximumAbsoluteCumulativeL > 1e-10 {
		t.Fatalf("cumulative residual exceeded tolerance: %.15g L", result.Summary.MaximumAbsoluteCumulativeL)
	}
}

func floatPointer(value float64) *float64 { return &value }

func closeEnough(left, right float64) bool {
	difference := left - right
	if difference < 0 {
		difference = -difference
	}
	return difference <= 1e-12
}
