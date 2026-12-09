package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/contracts"
)

type messageRepositoryStub struct {
	duplicate bool
	err       error
	calls     int
	payloads  [][]byte
}

func (r *messageRepositoryStub) ProcessMessage(_ context.Context, _ string, _ contracts.Message, hash, payload []byte) (bool, error) {
	r.calls++
	r.payloads = append(r.payloads, append([]byte(nil), payload...))
	if len(hash) != 32 {
		return false, errors.New("invalid hash")
	}
	return r.duplicate, r.err
}

func (*messageRepositoryStub) LatestObservations(context.Context, string) ([]contracts.Observation, error) {
	return nil, nil
}

func TestTelemetryIngestReturnsPerMessageDurabilityOutcomes(t *testing.T) {
	repository := &messageRepositoryStub{}
	service := NewTelemetryService(repository)
	valid := testMessage(uuid.NewString(), uuid.NewString(), 1)
	mismatch := testMessage(uuid.NewString(), uuid.NewString(), 2)
	mismatch.DeviceID = uuid.NewString()
	invalid := testMessage("not-a-uuid", valid.DeviceID, 3)

	acks := service.Ingest(context.Background(), valid.DeviceID, []contracts.Message{valid, mismatch, invalid})
	if len(acks) != 3 || acks[0].Status != "accepted" ||
		acks[1].Status != "rejected" || acks[1].Code != "device_identity_mismatch" ||
		acks[2].Status != "rejected" || acks[2].Code != "invalid_message" {
		t.Fatalf("unexpected per-message outcomes: %+v", acks)
	}
	if repository.calls != 1 {
		t.Fatalf("repository called %d times for one valid message", repository.calls)
	}

	repository.duplicate = true
	acks = service.Ingest(context.Background(), valid.DeviceID, []contracts.Message{valid})
	if acks[0].Status != "duplicate" {
		t.Fatalf("committed replay status = %q", acks[0].Status)
	}
	repository.err = ErrMessageConflict
	acks = service.Ingest(context.Background(), valid.DeviceID, []contracts.Message{valid})
	if acks[0].Status != "conflict" {
		t.Fatalf("changed identity payload status = %q", acks[0].Status)
	}
	repository.err = errors.New("database unavailable")
	acks = service.Ingest(context.Background(), valid.DeviceID, []contracts.Message{valid})
	if acks[0].Status != "retryable" {
		t.Fatalf("persistence failure status = %q", acks[0].Status)
	}
}

func TestCanonicalMessageNormalizesTimestampsAndJSONMapOrder(t *testing.T) {
	first := testMessage(uuid.NewString(), uuid.NewString(), 1)
	first.SentAt = time.Date(2026, 12, 9, 0, 0, 0, 0, time.FixedZone("one", 3600))
	first.Observations[0].Timestamp = "2026-12-09T00:00:00+01:00"
	first.Observations[0].SpatialContext = map[string]any{"site_id": "balcony", "support": "container"}
	second := first
	second.Observations = append([]contracts.Observation(nil), first.Observations...)
	second.Observations[0].SpatialContext = map[string]any{"support": "container", "site_id": "balcony"}
	second.SentAt = first.SentAt.UTC()
	second.Observations[0].Timestamp = "2026-12-08T23:00:00Z"

	firstCanonical, err := canonicalMessage(first)
	if err != nil {
		t.Fatal(err)
	}
	secondCanonical, err := canonicalMessage(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstCanonical) != string(secondCanonical) {
		t.Fatalf("equivalent wire payloads canonicalized differently:\n%s\n%s", firstCanonical, secondCanonical)
	}
}

func testMessage(messageID, deviceID string, sequence int64) contracts.Message {
	value := 0.25
	return contracts.Message{
		MessageID: messageID, DeviceID: deviceID, Type: "telemetry", Sequence: sequence,
		SentAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		Observations: []contracts.Observation{{
			Metric: "soil_water_content", Value: &value, Unit: "m3/m3",
			Timestamp: "2020-01-01T00:00:00Z", ProviderID: "virtual-node",
			SourceType: "simulation", QualityStatus: "valid",
			SpatialContext:     map[string]any{"site_id": "balcony", "support": "container"},
			TemporalResolution: "PT15M",
		}},
	}
}
