package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"
)

const (
	inputFixture  = "fixtures/observations.json"
	expectedTrace = "fixtures/expected-events.json"
	outputTrace   = "results/events.json"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	input, err := os.ReadFile(inputFixture)
	if err != nil {
		return fmt.Errorf("read %s: %w", inputFixture, err)
	}
	observations, err := decodeObservations(input)
	if err != nil {
		return err
	}
	events, err := Replay(NewVirtualDevice(3), observations, ReplayConfig{Interval: time.Second})
	if err != nil {
		return err
	}
	expectedData, err := os.ReadFile(expectedTrace)
	if err != nil {
		return fmt.Errorf("read %s: %w", expectedTrace, err)
	}
	var expected []ExpectedEvent
	if err := json.Unmarshal(expectedData, &expected); err != nil {
		return fmt.Errorf("decode expected events: %w", err)
	}
	if !reflect.DeepEqual(expectations(events), expected) {
		return fmt.Errorf("replay trace differs from %s", expectedTrace)
	}
	output, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		return fmt.Errorf("encode replay events: %w", err)
	}
	output = append(output, '\n')
	if err := os.MkdirAll(filepath.Dir(outputTrace), 0755); err != nil {
		return fmt.Errorf("create results directory: %w", err)
	}
	if err := os.WriteFile(outputTrace, output, 0644); err != nil {
		return fmt.Errorf("write %s: %w", outputTrace, err)
	}
	fmt.Printf("replayed %d observations; %d events match %s\n", len(observations), len(events), expectedTrace)
	return nil
}
