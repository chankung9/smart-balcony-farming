package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"smart-balcony-farming/internal/contracts"
)

type MessageRepository interface {
	ProcessMessage(context.Context, string, contracts.Message, []byte, []byte) (bool, error)
	LatestObservations(context.Context, string) ([]contracts.Observation, error)
}

type TelemetryService struct {
	repository MessageRepository
}

func NewTelemetryService(repository MessageRepository) *TelemetryService {
	return &TelemetryService{repository: repository}
}

func (s *TelemetryService) Ingest(ctx context.Context, deviceID string, messages []contracts.Message) []contracts.MessageAcknowledgement {
	acknowledgements := make([]contracts.MessageAcknowledgement, 0, len(messages))
	for _, message := range messages {
		ack := contracts.MessageAcknowledgement{
			MessageID: message.MessageID, Sequence: message.Sequence,
		}
		switch {
		case message.DeviceID != deviceID:
			ack.Status, ack.Code = "rejected", "device_identity_mismatch"
		case message.Validate() != nil:
			ack.Status, ack.Code = "rejected", "invalid_message"
		default:
			canonical, err := canonicalMessage(message)
			if err != nil {
				ack.Status, ack.Code = "rejected", "invalid_message"
			} else {
				hash := sha256.Sum256(canonical)
				duplicate, err := s.repository.ProcessMessage(ctx, deviceID, message, hash[:], canonical)
				switch {
				case err == ErrMessageConflict:
					ack.Status, ack.Code = "conflict", "message_identity_conflict"
				case err != nil:
					ack.Status, ack.Code = "retryable", "persistence_retryable"
				case duplicate:
					ack.Status = "duplicate"
				default:
					ack.Status = "accepted"
				}
			}
		}
		acknowledgements = append(acknowledgements, ack)
	}
	return acknowledgements
}

func (s *TelemetryService) Latest(ctx context.Context, deviceID string) ([]contracts.Observation, error) {
	return s.repository.LatestObservations(ctx, deviceID)
}

func canonicalMessage(message contracts.Message) ([]byte, error) {
	message.SentAt = message.SentAt.UTC()
	for i := range message.Observations {
		observedAt, err := time.Parse(time.RFC3339Nano, message.Observations[i].Timestamp)
		if err != nil {
			return nil, fmt.Errorf("normalize observation timestamp: %w", err)
		}
		message.Observations[i].Timestamp = observedAt.UTC().Format(time.RFC3339Nano)
	}
	for i := range message.Events {
		message.Events[i].OccurredAt = message.Events[i].OccurredAt.UTC()
	}
	return json.Marshal(message)
}
