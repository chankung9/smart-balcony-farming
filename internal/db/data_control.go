package db

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

func (d *PostgreSQL) ProcessMessage(
	ctx context.Context,
	deviceID string,
	message contracts.Message,
	payloadHash, canonicalPayload []byte,
) (bool, error) {
	duplicate := false
	err := pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO ingested_messages
				(device_id, message_id, message_type, canonical_payload_hash,
				 device_sequence, sent_at, payload)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (device_id, message_id) DO NOTHING`,
			deviceID, message.MessageID, message.Type, payloadHash,
			message.Sequence, message.SentAt, canonicalPayload,
		)
		if err != nil {
			return fmt.Errorf("insert idempotency record: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var existingHash []byte
			if err := tx.QueryRow(ctx, `
				SELECT canonical_payload_hash
				FROM ingested_messages
				WHERE device_id = $1 AND message_id = $2`,
				deviceID, message.MessageID,
			).Scan(&existingHash); err != nil {
				return fmt.Errorf("read existing idempotency record: %w", err)
			}
			if !bytes.Equal(existingHash, payloadHash) {
				return app.ErrMessageConflict
			}
			duplicate = true
			return nil
		}

		for i, observation := range message.Observations {
			payload, err := json.Marshal(observation)
			if err != nil {
				return fmt.Errorf("encode observation %d: %w", i, err)
			}
			observedAt, err := time.Parse(time.RFC3339Nano, observation.Timestamp)
			if err != nil {
				return fmt.Errorf("parse observation %d timestamp: %w", i, err)
			}
			provenance, err := json.Marshal(map[string]string{
				"provider_id": observation.ProviderID,
				"source_type": observation.SourceType,
			})
			if err != nil {
				return fmt.Errorf("encode observation %d provenance: %w", i, err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO observations
					(device_id, ingested_message_id, sensor_source_id, metric, value, unit,
					 observed_at, quality_status, provenance, spatial_context,
					 temporal_resolution, payload)
				SELECT $1, id, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
				FROM ingested_messages
				WHERE device_id = $1 AND message_id = $12`,
				deviceID, observation.ProviderID, observation.Metric, observation.Value,
				observation.Unit, observedAt, observation.QualityStatus, provenance,
				observation.SpatialContext, observation.TemporalResolution, payload,
				message.MessageID,
			); err != nil {
				return fmt.Errorf("insert observation %d: %w", i, err)
			}
		}
		for i, event := range message.Events {
			payload, err := json.Marshal(event.Payload)
			if err != nil {
				return fmt.Errorf("encode event %d: %w", i, err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO device_events (device_id, ingested_message_id, event_type, occurred_at, payload)
				SELECT $1, id, $2, $3, $4
				FROM ingested_messages
				WHERE device_id = $1 AND message_id = $5`,
				deviceID, event.EventType, event.OccurredAt, payload, message.MessageID,
			); err != nil {
				return fmt.Errorf("insert event %d: %w", i, err)
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, app.ErrMessageConflict) {
			return false, app.ErrMessageConflict
		}
		return false, err
	}
	return duplicate, nil
}

func (d *PostgreSQL) LatestObservations(ctx context.Context, deviceID string) ([]contracts.Observation, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT DISTINCT ON (sensor_source_id, metric)
			metric, value, unit, observed_at, sensor_source_id, provenance,
			quality_status, spatial_context, temporal_resolution
		FROM observations
		WHERE device_id = $1
		ORDER BY sensor_source_id, metric, observed_at DESC, ingested_at DESC, id DESC`,
		deviceID,
	)
	if err != nil {
		return nil, fmt.Errorf("query latest observations: %w", err)
	}
	defer rows.Close()
	observations := make([]contracts.Observation, 0)
	for rows.Next() {
		var observation contracts.Observation
		var observedAt time.Time
		var providerID, quality string
		var provenance, spatialContext []byte
		if err := rows.Scan(
			&observation.Metric, &observation.Value, &observation.Unit, &observedAt,
			&providerID, &provenance, &quality, &spatialContext, &observation.TemporalResolution,
		); err != nil {
			return nil, fmt.Errorf("scan latest observation: %w", err)
		}
		source := struct {
			ProviderID string `json:"provider_id"`
			SourceType string `json:"source_type"`
		}{}
		if err := json.Unmarshal(provenance, &source); err != nil {
			return nil, fmt.Errorf("decode observation provenance: %w", err)
		}
		if err := json.Unmarshal(spatialContext, &observation.SpatialContext); err != nil {
			return nil, fmt.Errorf("decode observation spatial context: %w", err)
		}
		observation.Timestamp = observedAt.UTC().Format(time.RFC3339Nano)
		observation.ProviderID = providerID
		observation.SourceType = source.SourceType
		observation.QualityStatus = quality
		observations = append(observations, observation)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest observations: %w", err)
	}
	return observations, nil
}

func (d *PostgreSQL) PublishDesiredState(
	ctx context.Context,
	deviceID string,
	policy contracts.Policy,
	configuration contracts.NodeConfiguration,
) (contracts.DesiredState, error) {
	var state contracts.DesiredState
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return state, fmt.Errorf("encode policy: %w", err)
	}
	configurationJSON, err := json.Marshal(configuration)
	if err != nil {
		return state, fmt.Errorf("encode configuration: %w", err)
	}
	err = pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, deviceID); err != nil {
			return fmt.Errorf("lock desired state revision: %w", err)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1)`, deviceID).Scan(&exists); err != nil {
			return fmt.Errorf("check device existence: %w", err)
		}
		if !exists {
			return app.ErrDeviceNotFound
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO policy_versions (version, policy)
			VALUES (DEFAULT, $1)
			RETURNING version`,
			policyJSON,
		).Scan(&state.PolicyVersion); err != nil {
			return fmt.Errorf("insert immutable policy version: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO configuration_versions (version, configuration)
			VALUES (DEFAULT, $1)
			RETURNING version`,
			configurationJSON,
		).Scan(&state.ConfigurationVersion); err != nil {
			return fmt.Errorf("insert immutable configuration version: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(MAX(revision), 0) + 1
			FROM device_desired_states
			WHERE device_id = $1`,
			deviceID,
		).Scan(&state.Revision); err != nil {
			return fmt.Errorf("allocate desired state revision: %w", err)
		}
		state.Policy = policy
		state.Configuration = configuration
		desiredJSON, err := json.Marshal(state)
		if err != nil {
			return fmt.Errorf("encode desired state snapshot: %w", err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO device_desired_states
				(device_id, revision, policy_version_id, configuration_version_id, desired)
			SELECT $1, $2, p.id, c.id, $5
			FROM policy_versions p, configuration_versions c
			WHERE p.version = $3 AND c.version = $4`,
			deviceID, state.Revision, state.PolicyVersion, state.ConfigurationVersion, desiredJSON,
		)
		if err != nil {
			return fmt.Errorf("insert desired state snapshot: %w", err)
		}
		return nil
	})
	if err != nil {
		return contracts.DesiredState{}, err
	}
	return state, nil
}

func (d *PostgreSQL) DesiredState(ctx context.Context, deviceID string) (contracts.DesiredState, error) {
	var raw []byte
	err := d.pool.QueryRow(ctx, `
		SELECT desired
		FROM device_desired_states
		WHERE device_id = $1
		ORDER BY revision DESC
		LIMIT 1`,
		deviceID,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.DesiredState{}, app.ErrDesiredStateMissing
	}
	if err != nil {
		return contracts.DesiredState{}, fmt.Errorf("query desired state: %w", err)
	}
	var state contracts.DesiredState
	if err := json.Unmarshal(raw, &state); err != nil {
		return contracts.DesiredState{}, fmt.Errorf("decode desired state: %w", err)
	}
	return state, nil
}

func (d *PostgreSQL) ReportState(ctx context.Context, deviceID string, report contracts.ReportedState) (bool, error) {
	report.ReportedAt = report.ReportedAt.UTC()
	payload, err := json.Marshal(report)
	if err != nil {
		return false, fmt.Errorf("encode reported state: %w", err)
	}
	inserted := false
	err = pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM device_desired_states
				WHERE device_id = $1 AND revision = $2
			)`,
			deviceID, report.DesiredRevision,
		).Scan(&exists); err != nil {
			return fmt.Errorf("validate reported desired revision: %w", err)
		}
		if !exists {
			return app.ErrInvalidReport
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO device_reported_states
				(device_id, desired_revision, observed_report_revision, reported, reported_at)
			VALUES ($1, $2, $2, $3, $4)`,
			deviceID, report.DesiredRevision, payload, report.ReportedAt,
		)
		if err != nil {
			return fmt.Errorf("insert reported state: %w", err)
		}
		inserted = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return inserted, nil
}

func (d *PostgreSQL) LatestReportedState(ctx context.Context, deviceID string) (contracts.ReportedState, error) {
	var raw []byte
	err := d.pool.QueryRow(ctx, `
		SELECT reported
		FROM device_reported_states
		WHERE device_id = $1
		ORDER BY desired_revision DESC, ingested_at DESC, id DESC
		LIMIT 1`,
		deviceID,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.ReportedState{}, app.ErrDesiredStateMissing
	}
	if err != nil {
		return contracts.ReportedState{}, fmt.Errorf("query latest reported state: %w", err)
	}
	var state contracts.ReportedState
	if err := json.Unmarshal(raw, &state); err != nil {
		return contracts.ReportedState{}, fmt.Errorf("decode reported state: %w", err)
	}
	return state, nil
}
