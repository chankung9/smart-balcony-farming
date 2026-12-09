package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type rowScanner interface {
	Scan(...any) error
}

func (d *PostgreSQL) ListManagedDevices(ctx context.Context, limit int) ([]contracts.ManagedDevice, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT d.id, d.name, d.status, d.created_at, MAX(m.ingested_at)
		FROM devices d
		LEFT JOIN ingested_messages m ON m.device_id = d.id
		GROUP BY d.id
		ORDER BY d.created_at DESC, d.id
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("query managed devices: %w", err)
	}
	defer rows.Close()
	devices := make([]contracts.ManagedDevice, 0)
	for rows.Next() {
		device, err := scanManagedDevice(rows)
		if err != nil {
			return nil, fmt.Errorf("scan managed device: %w", err)
		}
		devices = append(devices, device)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate managed devices: %w", err)
	}
	return devices, nil
}

func (d *PostgreSQL) ManagedDevice(ctx context.Context, id string) (contracts.ManagedDevice, error) {
	device, err := scanManagedDevice(d.pool.QueryRow(ctx, `
		SELECT d.id, d.name, d.status, d.created_at, MAX(m.ingested_at)
		FROM devices d
		LEFT JOIN ingested_messages m ON m.device_id = d.id
		WHERE d.id = $1
		GROUP BY d.id`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.ManagedDevice{}, app.ErrDeviceNotFound
	}
	if err != nil {
		return contracts.ManagedDevice{}, fmt.Errorf("query managed device: %w", err)
	}
	return device, nil
}

func scanManagedDevice(row rowScanner) (contracts.ManagedDevice, error) {
	var device contracts.ManagedDevice
	var lastSeen pgtype.Timestamptz
	if err := row.Scan(
		&device.ID, &device.Name, &device.Status, &device.CreatedAt, &lastSeen,
	); err != nil {
		return contracts.ManagedDevice{}, err
	}
	if lastSeen.Valid {
		lastSeenAt := lastSeen.Time.UTC()
		device.LastSeenAt = &lastSeenAt
	}
	return device, nil
}

func (d *PostgreSQL) LatestObservationHistory(ctx context.Context, deviceID string) ([]contracts.ObservationHistoryItem, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT DISTINCT ON (sensor_source_id, metric)
			id, payload, ingested_at, observed_at
		FROM observations
		WHERE device_id = $1
		ORDER BY sensor_source_id, metric, observed_at DESC, ingested_at DESC, id DESC`,
		deviceID,
	)
	if err != nil {
		return nil, fmt.Errorf("query latest observation history: %w", err)
	}
	items, err := scanObservationHistory(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		if err := d.requireDevice(ctx, deviceID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (d *PostgreSQL) ObservationHistory(ctx context.Context, deviceID string, limit int) ([]contracts.ObservationHistoryItem, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT id, payload, ingested_at, observed_at
		FROM observations
		WHERE device_id = $1
		ORDER BY observed_at DESC, ingested_at DESC, id DESC
		LIMIT $2`,
		deviceID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query observation history: %w", err)
	}
	items, err := scanObservationHistory(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		if err := d.requireDevice(ctx, deviceID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func scanObservationHistory(rows pgx.Rows) ([]contracts.ObservationHistoryItem, error) {
	defer rows.Close()
	items := make([]contracts.ObservationHistoryItem, 0)
	for rows.Next() {
		var item contracts.ObservationHistoryItem
		var payload []byte
		var observedAt time.Time
		if err := rows.Scan(&item.ID, &payload, &item.IngestedAt, &observedAt); err != nil {
			return nil, fmt.Errorf("scan observation history: %w", err)
		}
		if err := json.Unmarshal(payload, &item.Observation); err != nil {
			return nil, fmt.Errorf("decode observation history: %w", err)
		}
		item.Observation.Timestamp = observedAt.UTC().Format(time.RFC3339Nano)
		item.IngestedAt = item.IngestedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate observation history: %w", err)
	}
	return items, nil
}

func (d *PostgreSQL) EventHistory(ctx context.Context, deviceID string, limit int) ([]contracts.EventHistoryItem, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT id, event_type, occurred_at, ingested_at, payload
		FROM device_events
		WHERE device_id = $1
		ORDER BY occurred_at DESC, ingested_at DESC, id DESC
		LIMIT $2`,
		deviceID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query device event history: %w", err)
	}
	defer rows.Close()
	items := make([]contracts.EventHistoryItem, 0)
	for rows.Next() {
		var item contracts.EventHistoryItem
		var payload []byte
		if err := rows.Scan(
			&item.ID, &item.EventType, &item.OccurredAt, &item.IngestedAt, &payload,
		); err != nil {
			return nil, fmt.Errorf("scan device event history: %w", err)
		}
		if err := json.Unmarshal(payload, &item.Payload); err != nil {
			return nil, fmt.Errorf("decode device event history: %w", err)
		}
		item.OccurredAt = item.OccurredAt.UTC()
		item.IngestedAt = item.IngestedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate device event history: %w", err)
	}
	if len(items) == 0 {
		if err := d.requireDevice(ctx, deviceID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (d *PostgreSQL) DesiredStateHistory(ctx context.Context, deviceID string, limit int) ([]contracts.DesiredStateHistoryItem, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT desired, created_at
		FROM device_desired_states
		WHERE device_id = $1
		ORDER BY revision DESC
		LIMIT $2`,
		deviceID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query desired state history: %w", err)
	}
	defer rows.Close()
	items := make([]contracts.DesiredStateHistoryItem, 0)
	for rows.Next() {
		var item contracts.DesiredStateHistoryItem
		var desired []byte
		if err := rows.Scan(&desired, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan desired state history: %w", err)
		}
		if err := json.Unmarshal(desired, &item.DesiredState); err != nil {
			return nil, fmt.Errorf("decode desired state history: %w", err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate desired state history: %w", err)
	}
	if len(items) == 0 {
		if err := d.requireDevice(ctx, deviceID); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (d *PostgreSQL) Reconciliation(ctx context.Context, deviceID string) (contracts.Reconciliation, error) {
	var desiredJSON, reportedJSON []byte
	err := d.pool.QueryRow(ctx, `
		SELECT desired.desired, reported.reported
		FROM devices d
		LEFT JOIN LATERAL (
			SELECT desired
			FROM device_desired_states
			WHERE device_id = d.id
			ORDER BY revision DESC
			LIMIT 1
		) desired ON true
		LEFT JOIN LATERAL (
			SELECT reported
			FROM device_reported_states
			WHERE device_id = d.id
			ORDER BY desired_revision DESC, ingested_at DESC, id DESC
			LIMIT 1
		) reported ON true
		WHERE d.id = $1`,
		deviceID,
	).Scan(&desiredJSON, &reportedJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Reconciliation{}, app.ErrDeviceNotFound
	}
	if err != nil {
		return contracts.Reconciliation{}, fmt.Errorf("query reconciliation snapshot: %w", err)
	}
	snapshot := contracts.Reconciliation{}
	if len(desiredJSON) > 0 {
		var desired contracts.DesiredState
		if err := json.Unmarshal(desiredJSON, &desired); err != nil {
			return contracts.Reconciliation{}, fmt.Errorf("decode desired reconciliation state: %w", err)
		}
		snapshot.Desired = &desired
	}
	if len(reportedJSON) > 0 {
		var reported contracts.ReportedState
		if err := json.Unmarshal(reportedJSON, &reported); err != nil {
			return contracts.Reconciliation{}, fmt.Errorf("decode reported reconciliation state: %w", err)
		}
		snapshot.Reported = &reported
	}
	return snapshot, nil
}

func (d *PostgreSQL) requireDevice(ctx context.Context, deviceID string) error {
	var exists bool
	if err := d.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1)`, deviceID).Scan(&exists); err != nil {
		return fmt.Errorf("check managed device existence: %w", err)
	}
	if !exists {
		return app.ErrDeviceNotFound
	}
	return nil
}
