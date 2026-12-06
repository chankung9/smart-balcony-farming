package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

type PolicyUpdateFile struct {
	Step int    `json:"step"`
	File string `json:"file"`
}

type ExperimentDefinition struct {
	Simulation    SimulationConfig   `json:"simulation"`
	PolicyFile    string             `json:"policy_file"`
	PolicyUpdates []PolicyUpdateFile `json:"policy_updates"`
}

type Comparison struct {
	InitialConditionsMatch bool             `json:"initial_conditions_match"`
	ForcingAndClockMatch   bool             `json:"forcing_and_clock_match"`
	Checks                 ComparisonChecks `json:"checks"`
	SharedSimulationSetup  SimulationConfig `json:"shared_simulation_setup"`
	Baseline               RunSummary       `json:"baseline"`
	ClosedLoop             RunSummary       `json:"closed_loop"`
}

type ComparisonChecks struct {
	RunConfigurationsMatch           bool `json:"run_configurations_match"`
	InitialWaterConfigurationMatches bool `json:"initial_water_configuration_matches"`
	InitialStorageMatches            bool `json:"initial_storage_matches"`
	IntervalCountsMatch              bool `json:"interval_counts_match"`
	StepSizesMatch                   bool `json:"step_sizes_match"`
	StartAndLogicalTimestampsMatch   bool `json:"start_and_logical_timestamps_match"`
	RainForcingMatches               bool `json:"rain_forcing_matches"`
	ETDemandForcingMatches           bool `json:"et_demand_forcing_matches"`
}

func execute(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: go run .")
	}
	experiment, policyData, updates, err := loadExperiment(".")
	if err != nil {
		return err
	}
	baseline, err := RunSimulation(experiment.Simulation, "baseline", SimulationOptions{})
	if err != nil {
		return fmt.Errorf("baseline simulation: %w", err)
	}
	closedLoop, err := RunSimulation(experiment.Simulation, "closed_loop", SimulationOptions{
		PolicyData: policyData, PolicyUpdates: updates,
	})
	if err != nil {
		return fmt.Errorf("closed-loop simulation: %w", err)
	}
	if err := writeArtifacts("results", baseline, closedLoop, experiment.Simulation); err != nil {
		return err
	}
	return nil
}

func loadExperiment(directory string) (ExperimentDefinition, []byte, []PolicyUpdate, error) {
	definition := ExperimentDefinition{}
	experimentData, err := os.ReadFile(filepath.Join(directory, "experiment.json"))
	if err != nil {
		return definition, nil, nil, fmt.Errorf("read experiment definition: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(experimentData))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&definition); err != nil {
		return definition, nil, nil, fmt.Errorf("decode experiment definition: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return definition, nil, nil, fmt.Errorf("experiment definition must contain one JSON document")
	}
	definition.Simulation = definition.Simulation.WithDefaults()
	if _, err := definition.Simulation.Validate(); err != nil {
		return definition, nil, nil, err
	}
	if definition.PolicyFile == "" {
		return definition, nil, nil, fmt.Errorf("policy_file is required")
	}
	policyData, err := os.ReadFile(filepath.Join(directory, definition.PolicyFile))
	if err != nil {
		return definition, nil, nil, fmt.Errorf("read policy %q: %w", definition.PolicyFile, err)
	}
	if _, err := decodePolicy(policyData); err != nil {
		return definition, nil, nil, fmt.Errorf("validate initial policy: %w", err)
	}
	updates := make([]PolicyUpdate, 0, len(definition.PolicyUpdates))
	for _, updateFile := range definition.PolicyUpdates {
		data, err := os.ReadFile(filepath.Join(directory, updateFile.File))
		if err != nil {
			return definition, nil, nil, fmt.Errorf("read policy update %q: %w", updateFile.File, err)
		}
		updates = append(updates, PolicyUpdate{Step: updateFile.Step, Data: data})
	}
	return definition, policyData, updates, nil
}

func writeArtifacts(directory string, baseline, closedLoop SimulationResult, config SimulationConfig) error {
	comparison := compareRuns(baseline, closedLoop, config)
	if err := os.MkdirAll(directory, 0755); err != nil {
		return fmt.Errorf("create results directory: %w", err)
	}
	outputs := []struct {
		name string
		data any
	}{
		{name: "baseline.json", data: baseline},
		{name: "closed-loop.json", data: closedLoop},
		{name: "comparison.json", data: comparison},
	}
	for _, output := range outputs {
		data, err := json.MarshalIndent(output.data, "", "  ")
		if err != nil {
			return fmt.Errorf("encode %s: %w", output.name, err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(filepath.Join(directory, output.name), data, 0644); err != nil {
			return fmt.Errorf("write %s: %w", output.name, err)
		}
	}
	return nil
}

func compareRuns(baseline, closedLoop SimulationResult, config SimulationConfig) Comparison {
	config = config.WithDefaults()
	comparison := Comparison{
		SharedSimulationSetup: config,
		Baseline:              baseline.Summary,
		ClosedLoop:            closedLoop.Summary,
	}
	clock, err := config.Validate()
	if err != nil {
		return comparison
	}
	comparison.Checks.RunConfigurationsMatch = baseline.Config == config && closedLoop.Config == config
	comparison.Checks.InitialWaterConfigurationMatches =
		baseline.Config.Model == config.Model && closedLoop.Config.Model == config.Model
	expectedInitialStorage := config.Model.InitialVWC * config.Model.VolumeL
	comparison.Checks.InitialStorageMatches =
		firstStorageMatches(baseline, expectedInitialStorage) && firstStorageMatches(closedLoop, expectedInitialStorage)
	comparison.InitialConditionsMatch =
		comparison.Checks.InitialWaterConfigurationMatches && comparison.Checks.InitialStorageMatches
	comparison.Checks.IntervalCountsMatch =
		len(baseline.Records) == clock.Steps && len(closedLoop.Records) == clock.Steps &&
			baseline.Summary.IntervalCount == clock.Steps && closedLoop.Summary.IntervalCount == clock.Steps
	comparison.Checks.StepSizesMatch =
		baseline.Config.StepMinutes == config.StepMinutes && closedLoop.Config.StepMinutes == config.StepMinutes
	comparison.Checks.StartAndLogicalTimestampsMatch =
		runTimestampsMatch(baseline, clock) && runTimestampsMatch(closedLoop, clock)
	comparison.Checks.RainForcingMatches =
		runRainMatches(baseline, config, clock) && runRainMatches(closedLoop, config, clock)
	comparison.Checks.ETDemandForcingMatches =
		runETDemandMatches(baseline, config, clock) && runETDemandMatches(closedLoop, config, clock)
	checks := comparison.Checks
	comparison.ForcingAndClockMatch =
		checks.RunConfigurationsMatch && checks.IntervalCountsMatch && checks.StepSizesMatch &&
			checks.StartAndLogicalTimestampsMatch && checks.RainForcingMatches && checks.ETDemandForcingMatches
	return comparison
}

func firstStorageMatches(result SimulationResult, expected float64) bool {
	return len(result.Records) > 0 && withinTolerance(result.Records[0].WaterBalance.StartL, expected)
}

func runTimestampsMatch(result SimulationResult, clock LogicalClock) bool {
	if len(result.Records) != clock.Steps {
		return false
	}
	for step, record := range result.Records {
		expected, err := clock.Timestamp(step)
		if err != nil || record.Step != step || record.Timestamp != expected {
			return false
		}
	}
	return true
}

func runRainMatches(result SimulationResult, config SimulationConfig, clock LogicalClock) bool {
	if len(result.Records) != clock.Steps {
		return false
	}
	expected := config.RainMMDay * float64(config.StepMinutes) / 1440 * config.Model.AreaM2
	for _, record := range result.Records {
		if !withinTolerance(record.WaterBalance.RainL, expected) {
			return false
		}
	}
	return true
}

func runETDemandMatches(result SimulationResult, config SimulationConfig, clock LogicalClock) bool {
	if len(result.Records) != clock.Steps {
		return false
	}
	expected := config.ETMMDay * float64(config.StepMinutes) / 1440 * config.Model.AreaM2
	for _, record := range result.Records {
		actualDemand := record.WaterBalance.ETL + record.WaterBalance.UnmetETL
		if !withinTolerance(actualDemand, expected) {
			return false
		}
	}
	return true
}

func withinTolerance(actual, expected float64) bool {
	return !math.IsNaN(actual) && !math.IsInf(actual, 0) &&
		!math.IsNaN(expected) && !math.IsInf(expected, 0) &&
		math.Abs(actual-expected) <= 1e-10
}

func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
