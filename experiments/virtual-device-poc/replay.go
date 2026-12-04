package main

import (
	"fmt"
	"time"
)

type Device interface {
	Send(sequence int, executionTime time.Duration, observation Observation) error
	Recover(executionTime time.Duration) error
}

type Event struct {
	Sequence     int          `json:"sequence"`
	Kind         string       `json:"kind"`
	LogicalTime  string       `json:"logical_time"`
	Observation  *Observation `json:"observation,omitempty"`
	ErrorMessage string       `json:"error,omitempty"`
}

type ExpectedEvent struct {
	Sequence     int                  `json:"sequence"`
	Kind         string               `json:"kind"`
	LogicalTime  string               `json:"logical_time"`
	ErrorMessage string               `json:"error,omitempty"`
	Observation  *ExpectedObservation `json:"observation,omitempty"`
}

type ExpectedObservation struct {
	Timestamp     string   `json:"timestamp"`
	QualityStatus string   `json:"quality_status"`
	Value         *float64 `json:"value"`
}

type ReplayConfig struct {
	Interval time.Duration
}

func expectations(events []Event) []ExpectedEvent {
	result := make([]ExpectedEvent, len(events))
	for i, event := range events {
		expected := ExpectedEvent{
			Sequence: event.Sequence, Kind: event.Kind,
			LogicalTime: event.LogicalTime, ErrorMessage: event.ErrorMessage,
		}
		if event.Observation != nil {
			expected.Observation = &ExpectedObservation{
				Timestamp:     event.Observation.Timestamp,
				QualityStatus: event.Observation.QualityStatus,
				Value:         event.Observation.Value,
			}
		}
		result[i] = expected
	}
	return result
}

type VirtualDevice struct {
	failOnceAt map[int]bool
}

func NewVirtualDevice(failOnceAt ...int) *VirtualDevice {
	failures := make(map[int]bool, len(failOnceAt))
	for _, sequence := range failOnceAt {
		failures[sequence] = true
	}
	return &VirtualDevice{failOnceAt: failures}
}

func (d *VirtualDevice) Send(sequence int, _ time.Duration, _ Observation) error {
	if d.failOnceAt[sequence] {
		delete(d.failOnceAt, sequence)
		return fmt.Errorf("injected transient device fault")
	}
	return nil
}

func (d *VirtualDevice) Recover(_ time.Duration) error { return nil }

func Replay(device Device, observations []Observation, config ReplayConfig) ([]Event, error) {
	if device == nil {
		return nil, fmt.Errorf("device is required")
	}
	if config.Interval <= 0 {
		return nil, fmt.Errorf("logical interval must be positive")
	}
	if err := validateOrdered(observations); err != nil {
		return nil, err
	}
	lastSequence := time.Duration(len(observations) - 1)
	if lastSequence > 0 && config.Interval > time.Duration(1<<63-1)/lastSequence {
		return nil, fmt.Errorf("logical schedule exceeds duration range")
	}

	events := make([]Event, 0, len(observations))
	for sequence, observation := range observations {
		logicalTime := time.Duration(sequence) * config.Interval
		deviceObservation, err := cloneObservation(observation)
		if err != nil {
			return events, fmt.Errorf("prepare observation %d for device: %w", sequence, err)
		}
		if err := device.Send(sequence, logicalTime, deviceObservation); err != nil {
			events = append(events, Event{
				Sequence: sequence, Kind: "fault",
				LogicalTime: logicalTime.String(), ErrorMessage: err.Error(),
			})
			if recoverErr := device.Recover(logicalTime); recoverErr != nil {
				return events, fmt.Errorf("recover device at sequence %d: %w", sequence, recoverErr)
			}
			events = append(events, Event{
				Sequence: sequence, Kind: "recovery", LogicalTime: logicalTime.String(),
			})
			deviceObservation, err = cloneObservation(observation)
			if err != nil {
				return events, fmt.Errorf("prepare observation %d for retry: %w", sequence, err)
			}
			if retryErr := device.Send(sequence, logicalTime, deviceObservation); retryErr != nil {
				return events, fmt.Errorf("retry observation %d after recovery: %w", sequence, retryErr)
			}
		}

		copy := observation
		events = append(events, Event{
			Sequence: sequence, Kind: "observation",
			LogicalTime: logicalTime.String(), Observation: &copy,
		})
	}
	return events, nil
}
