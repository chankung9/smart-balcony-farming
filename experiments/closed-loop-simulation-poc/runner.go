package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
	SharedSimulationSetup  SimulationConfig `json:"shared_simulation_setup"`
	Baseline               RunSummary       `json:"baseline"`
	ClosedLoop             RunSummary       `json:"closed_loop"`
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
	comparison := Comparison{
		InitialConditionsMatch: baselineInitial(baseline, config) && baselineInitial(closedLoop, config),
		ForcingAndClockMatch:   baseline.Summary.IntervalCount == closedLoop.Summary.IntervalCount,
		SharedSimulationSetup:  config,
		Baseline:               baseline.Summary,
		ClosedLoop:             closedLoop.Summary,
	}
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

func baselineInitial(result SimulationResult, config SimulationConfig) bool {
	if len(result.Records) == 0 {
		return false
	}
	return result.Records[0].WaterBalance.StartL == config.Model.InitialVWC*config.Model.VolumeL
}

func main() {
	if err := execute(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
