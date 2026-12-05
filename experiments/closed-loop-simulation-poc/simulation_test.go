package main

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	comparison := compareRuns(baseline, closed, experiment.Simulation)
	if !comparison.InitialConditionsMatch || !comparison.ForcingAndClockMatch ||
		!comparison.Checks.RunConfigurationsMatch || !comparison.Checks.InitialWaterConfigurationMatches ||
		!comparison.Checks.InitialStorageMatches || !comparison.Checks.IntervalCountsMatch ||
		!comparison.Checks.StepSizesMatch || !comparison.Checks.StartAndLogicalTimestampsMatch ||
		!comparison.Checks.RainForcingMatches || !comparison.Checks.ETDemandForcingMatches {
		t.Fatalf("matching runs failed comparison checks: %+v", comparison)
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

func TestComparisonRejectsMismatchedInputs(t *testing.T) {
	experiment, policy, updates, err := loadExperiment(".")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := RunSimulation(experiment.Simulation, "baseline", SimulationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := RunSimulation(experiment.Simulation, "closed_loop", SimulationOptions{
		PolicyData: policy, PolicyUpdates: updates,
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name             string
		mutate           func(*SimulationResult)
		wantInitialMatch bool
		wantForcingMatch bool
	}{
		{
			name: "same count but different timestamp",
			mutate: func(run *SimulationResult) {
				run.Records[7].Timestamp = "2026-01-02T00:00:00+07:00"
			},
			wantInitialMatch: true,
		},
		{
			name: "different interval count",
			mutate: func(run *SimulationResult) {
				run.Records = run.Records[:len(run.Records)-1]
			},
			wantInitialMatch: true,
		},
		{
			name: "different time step",
			mutate: func(run *SimulationResult) {
				run.Config.StepMinutes = 30
			},
			wantInitialMatch: true,
		},
		{
			name: "different model configuration",
			mutate: func(run *SimulationResult) {
				run.Config.Model.CapacityVWC = .44
			},
			wantInitialMatch: false,
		},
		{
			name: "different initial storage",
			mutate: func(run *SimulationResult) {
				run.Records[0].WaterBalance.StartL += .01
			},
			wantInitialMatch: false,
			wantForcingMatch: true,
		},
		{
			name: "different rain forcing",
			mutate: func(run *SimulationResult) {
				run.Records[7].WaterBalance.RainL += .01
			},
			wantInitialMatch: true,
		},
		{
			name: "different ET demand",
			mutate: func(run *SimulationResult) {
				run.Records[7].WaterBalance.UnmetETL += .01
			},
			wantInitialMatch: true,
		},
		{
			name: "different configured simulation start",
			mutate: func(run *SimulationResult) {
				run.Config.Start = "2026-01-02T00:00:00+07:00"
			},
			wantInitialMatch: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mutated := closed
			mutated.Records = append([]IntervalRecord(nil), closed.Records...)
			test.mutate(&mutated)
			comparison := compareRuns(baseline, mutated, experiment.Simulation)
			if comparison.ForcingAndClockMatch != test.wantForcingMatch {
				t.Fatalf("forcing/clock comparison=%t, want %t; checks=%+v",
					comparison.ForcingAndClockMatch, test.wantForcingMatch, comparison.Checks)
			}
			if comparison.InitialConditionsMatch != test.wantInitialMatch {
				t.Fatalf("initial-condition comparison=%t, want %t", comparison.InitialConditionsMatch, test.wantInitialMatch)
			}
		})
	}
}

func TestSequentialActionsUseActualLogicalTimeline(t *testing.T) {
	observation := dryObservation()

	t.Run("collective duration exceeds interval and rejection consumes no time", func(t *testing.T) {
		node := newSequentialTestNode(t, []int{30, 30, 10}, 0, nil)
		result := node.Process(0, 0, 50*time.Second, observation)
		if len(result.Executions) != 2 || len(result.SafetyRejections) != 1 {
			t.Fatalf("unexpected sequential result: %+v", result)
		}
		if result.Executions[0].LogicalStartOffset != "0s" || result.Executions[0].LogicalEndOffset != "30s" ||
			result.Executions[1].LogicalStartOffset != "30s" || result.Executions[1].LogicalEndOffset != "40s" {
			t.Fatalf("accepted commands have incorrect logical times: %+v", result.Executions)
		}
		rejection := result.SafetyRejections[0]
		if rejection.LogicalStartOffset != "30s" || rejection.ProposedLogicalEnd != "1m0s" {
			t.Fatalf("rejected action timing was not reported: %+v", rejection)
		}
	})

	t.Run("collective duration fits interval", func(t *testing.T) {
		node := newSequentialTestNode(t, []int{20, 30}, 0, nil)
		result := node.Process(0, 0, 50*time.Second, observation)
		if len(result.Executions) != 2 || len(result.SafetyRejections) != 0 ||
			result.Executions[0].LogicalEndOffset != "20s" ||
			result.Executions[1].LogicalStartOffset != "20s" ||
			result.Executions[1].LogicalEndOffset != "50s" {
			t.Fatalf("fitting actions did not execute sequentially: %+v", result)
		}
	})

	t.Run("cooldown uses previous action end", func(t *testing.T) {
		node := newSequentialTestNode(t, []int{10, 10}, 15, nil)
		result := node.Process(0, 0, 60*time.Second, observation)
		if len(result.Executions) != 1 || len(result.SafetyRejections) != 1 ||
			result.SafetyRejections[0].LogicalStartOffset != "10s" {
			t.Fatalf("cooldown did not use sequential command time: %+v", result)
		}
	})

	t.Run("partial failure advances by actual duration", func(t *testing.T) {
		node := newSequentialTestNode(t, []int{30, 20}, 0, map[int]int{0: 10})
		result := node.Process(0, 0, 60*time.Second, observation)
		if len(result.Executions) != 2 || result.Executions[0].Status != "failed" ||
			result.Executions[0].ActualDurationSecond != 10 ||
			result.Executions[0].LogicalEndOffset != "10s" ||
			result.Executions[1].LogicalStartOffset != "10s" ||
			result.Executions[1].LogicalEndOffset != "30s" {
			t.Fatalf("partial failure timeline was not accounted for: %+v", result)
		}
	})
}

func TestSafetyAccountingAcrossLogicalIntervalAndDayBoundaries(t *testing.T) {
	observation := dryObservation()
	guard, err := NewSafetyGuard(SafetyConfig{
		MaxPumpDurationSeconds: 60, MaxDailyDeliveredL: .5,
	}, .6)
	if err != nil {
		t.Fatal(err)
	}
	command := Command{Actuator: "water_pump", DurationSecond: 30}
	if err := guard.Validate(observation, command, 0, time.Minute); err != nil {
		t.Fatal(err)
	}
	guard.RecordDelivery(0, 30, .3)
	if err := guard.Validate(observation, command, 15*time.Minute, time.Minute); err == nil {
		t.Fatal("daily delivery from a previous interval was not counted")
	}
	if err := guard.Validate(observation, command, 24*time.Hour, time.Minute); err != nil {
		t.Fatalf("daily total did not reset at logical day boundary: %v", err)
	}
	guard.RecordDelivery(24*time.Hour, 30, .3)
	if err := guard.Validate(observation, command, 24*time.Hour+15*time.Minute, time.Minute); err == nil {
		t.Fatal("daily delivery was not retained across intervals in the new day")
	}

	crossingGuard, err := NewSafetyGuard(SafetyConfig{
		MaxPumpDurationSeconds: 60, MaxDailyDeliveredL: .5,
	}, .6)
	if err != nil {
		t.Fatal(err)
	}
	crossingStart := 24*time.Hour - 30*time.Second
	crossingCommand := Command{Actuator: "water_pump", DurationSecond: 60}
	if err := crossingGuard.Validate(observation, crossingCommand, crossingStart, 90*time.Second); err != nil {
		t.Fatalf("safe delivery split across logical days was rejected: %v", err)
	}
	crossingGuard.RecordDelivery(crossingStart, 60, .6)
	if err := crossingGuard.Validate(observation, command, 24*time.Hour+time.Minute, time.Minute); err == nil {
		t.Fatal("post-midnight delivery accounting omitted the prior partial action")
	}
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

func newSequentialTestNode(t *testing.T, durations []int, cooldownMinutes int, failures map[int]int) *AutonomousNode {
	t.Helper()
	parameters := map[string]float64{"dry_threshold": .3}
	actions := make([]PolicyAction, 0, len(durations))
	for index, duration := range durations {
		name := fmt.Sprintf("duration_%d", index)
		parameters[name] = float64(duration)
		actions = append(actions, PolicyAction{
			Actuator: "water_pump", DurationParameter: name,
		})
	}
	policyData, err := json.Marshal(Policy{
		PolicyID: "sequential-test", Version: "1",
		Parameters: parameters,
		Rules: []PolicyRule{{
			ID: "dry", Condition: PolicyCondition{
				Metric: "soil_water_content", Operator: "<", Parameter: "dry_threshold",
			}, Actions: actions,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := NewPolicyEngine(policyData)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := NewSafetyGuard(SafetyConfig{
		MaxPumpDurationSeconds: 60, MaxDailyDeliveredL: 100,
		MinimumCooldownMinutes: cooldownMinutes,
	}, .6)
	if err != nil {
		t.Fatal(err)
	}
	pump, err := NewVirtualWaterPump(.6, failures)
	if err != nil {
		t.Fatal(err)
	}
	node, err := NewAutonomousNode(engine, guard, pump)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

func dryObservation() Observation {
	return Observation{
		Metric: "soil_water_content", Value: floatPointer(.2), Unit: "m3/m3",
		Timestamp: "2026-01-01T00:00:00Z", ProviderID: "test",
		SourceType: "simulation", QualityStatus: "valid",
		SpatialContext:     map[string]any{"site_id": "test", "support": "whole_container_soil_volume"},
		TemporalResolution: "PT15M",
	}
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
