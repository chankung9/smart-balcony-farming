package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

func testFixture(t *testing.T) []Observation {
	t.Helper()
	data, err := os.ReadFile("fixtures/observations.json")
	if err != nil {
		t.Fatal(err)
	}
	observations, err := decodeObservations(data)
	if err != nil {
		t.Fatal(err)
	}
	return observations
}

func TestReplayMatchesFixedExpectedTraceAndPreservesMetadata(t *testing.T) {
	observations := testFixture(t)
	events, err := Replay(NewVirtualDevice(3), observations, ReplayConfig{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	expectedData, err := os.ReadFile("fixtures/expected-events.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected []ExpectedEvent
	if err := json.Unmarshal(expectedData, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expectations(events), expected) {
		t.Fatalf("unexpected event trace:\n%#v", expectations(events))
	}

	observationEvents := 0
	for _, event := range events {
		if event.Observation == nil {
			continue
		}
		if !reflect.DeepEqual(*event.Observation, observations[event.Sequence]) {
			t.Errorf("observation %d metadata changed during replay", event.Sequence)
		}
		observationEvents++
	}
	if observationEvents != len(observations) {
		t.Fatalf("got %d observation events, want %d", observationEvents, len(observations))
	}
}

func TestReplayIsRepeatableAndUsesLogicalTime(t *testing.T) {
	observations := testFixture(t)
	config := ReplayConfig{Interval: 250 * time.Millisecond}
	first, err := Replay(NewVirtualDevice(3), observations, config)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Replay(NewVirtualDevice(3), observations, config)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("identical fixture and fault schedule produced different events")
	}
	if first[0].LogicalTime != "0s" || first[1].LogicalTime != "250ms" ||
		first[3].LogicalTime != "750ms" || first[4].LogicalTime != "750ms" {
		t.Fatalf("unexpected logical schedule: %#v", first)
	}
}

func TestQualityStatesKeepZeroAndRepeatedValuesDistinct(t *testing.T) {
	observation := testFixture(t)[0]
	zero := 0.0
	observation.Value = &zero
	if _, err := observation.Validate(); err != nil {
		t.Fatalf("valid zero rejected: %v", err)
	}

	for _, status := range []string{"missing", "invalid", "unsupported"} {
		observation.QualityStatus = status
		observation.Value = nil
		if _, err := observation.Validate(); err != nil {
			t.Errorf("%s observation rejected: %v", status, err)
		}
	}

	repeated := testFixture(t)
	repeatedValue := *repeated[1].Value
	repeated[2].Value = &repeatedValue
	if repeated[1].QualityStatus != "valid" || repeated[6].QualityStatus != "valid" {
		t.Fatal("repeated values must remain valid without a separate detector")
	}
	if _, err := repeated[2].Validate(); err != nil {
		t.Fatalf("repeated valid value rejected: %v", err)
	}
}

type countingDevice struct {
	sends      int
	recovers   int
	recoverErr error
}

func (d *countingDevice) Send(int, time.Duration, Observation) error {
	d.sends++
	return nil
}

func (d *countingDevice) Recover(time.Duration) error {
	d.recovers++
	return d.recoverErr
}

func TestOrderingValidationPrecedesDeviceCalls(t *testing.T) {
	observations := testFixture(t)
	observations[1], observations[2] = observations[2], observations[1]
	device := &countingDevice{}
	if _, err := Replay(device, observations, ReplayConfig{Interval: time.Second}); err == nil {
		t.Fatal("out-of-order observations accepted")
	}
	if device.sends != 0 || device.recovers != 0 {
		t.Fatalf("device called before validation: %#v", device)
	}
}

type mutatingDevice struct{}

func (mutatingDevice) Send(_ int, _ time.Duration, observation Observation) error {
	observation.SpatialContext["site_id"] = "changed-by-device"
	return nil
}

func (mutatingDevice) Recover(time.Duration) error { return nil }

func TestDeviceCannotMutateRecordedObservationMetadata(t *testing.T) {
	observations := testFixture(t)[:1]
	events, err := Replay(mutatingDevice{}, observations, ReplayConfig{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if got := events[0].Observation.SpatialContext["site_id"]; got != "balcony-experiment-01" {
		t.Fatalf("device mutated recorded metadata: %v", got)
	}
	if got := observations[0].SpatialContext["site_id"]; got != "balcony-experiment-01" {
		t.Fatalf("device mutated input metadata: %v", got)
	}
}

type unrecoverableDevice struct{}

func (unrecoverableDevice) Send(int, time.Duration, Observation) error {
	return errors.New("device unavailable")
}

func (unrecoverableDevice) Recover(time.Duration) error {
	return errors.New("recovery failed")
}

func TestRecoveryErrorsAreReturned(t *testing.T) {
	_, err := Replay(unrecoverableDevice{}, testFixture(t)[:1], ReplayConfig{Interval: time.Second})
	if err == nil {
		t.Fatal("recovery failure was hidden")
	}
}

type failedRetryDevice struct {
	sends    int
	recovers int
}

func (d *failedRetryDevice) Send(int, time.Duration, Observation) error {
	d.sends++
	if d.sends == 1 {
		return errors.New("initial send failed")
	}
	return errors.New("retry failed")
}

func (d *failedRetryDevice) Recover(time.Duration) error {
	d.recovers++
	return nil
}

func TestSuccessfulRecoveryWithFailedRetryReturnsError(t *testing.T) {
	device := &failedRetryDevice{}
	events, err := Replay(device, testFixture(t)[:1], ReplayConfig{Interval: time.Second})
	if err == nil || err.Error() != "retry observation 0 after recovery: retry failed" {
		t.Fatalf("unexpected retry result: %v", err)
	}
	if device.sends != 2 || device.recovers != 1 {
		t.Fatalf("unexpected device calls after failed retry: %#v", device)
	}
	if len(events) != 2 || events[0].Kind != "fault" || events[1].Kind != "recovery" {
		t.Fatalf("failed retry was reported as a successful observation: %#v", events)
	}
}

func TestInvalidObservationDoesNotReachDevice(t *testing.T) {
	observations := testFixture(t)[:1]
	observations[0].Value = nil
	device := &countingDevice{}
	if _, err := Replay(device, observations, ReplayConfig{Interval: time.Second}); err == nil {
		t.Fatal("valid observation with null value accepted")
	}
	if device.sends != 0 {
		t.Fatalf("device received invalid input: %d sends", device.sends)
	}
}

func TestLogicalTimeOverflowIsRejectedBeforeDeviceCalls(t *testing.T) {
	device := &countingDevice{}
	_, err := Replay(device, testFixture(t)[:3], ReplayConfig{Interval: time.Duration(1<<63 - 1)})
	if err == nil {
		t.Fatal("overflowing logical schedule accepted")
	}
	if device.sends != 0 {
		t.Fatalf("device called before schedule validation: %d sends", device.sends)
	}
}

func TestEmptyReplayIsRejectedBeforeDeviceCalls(t *testing.T) {
	device := &countingDevice{}
	if _, err := Replay(device, nil, ReplayConfig{Interval: time.Second}); err == nil {
		t.Fatal("empty replay accepted")
	}
	if device.sends != 0 {
		t.Fatalf("device called for empty replay: %d sends", device.sends)
	}
}
