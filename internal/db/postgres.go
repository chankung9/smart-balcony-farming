package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type PostgreSQL struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, databaseURL string) (*PostgreSQL, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	return &PostgreSQL{pool: pool}, nil
}

func (d *PostgreSQL) Close() {
	d.pool.Close()
}

func (d *PostgreSQL) Ping(ctx context.Context) error {
	return d.pool.Ping(ctx)
}

func (d *PostgreSQL) Pool() *pgxpool.Pool {
	return d.pool
}

func (d *PostgreSQL) RegisterDevice(ctx context.Context, name string, tokenHash []byte) (contracts.Device, error) {
	var device contracts.Device
	err := pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO devices (name, status)
			VALUES ($1, 'active')
			RETURNING id, name, status, created_at`,
			name,
		).Scan(&device.ID, &device.Name, &device.Status, &device.CreatedAt)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO device_credentials (device_id, token_hash, status)
			VALUES ($1, $2, 'active')`,
			device.ID, tokenHash,
		)
		return err
	})
	if err != nil {
		return contracts.Device{}, registrationError(err)
	}
	return device, nil
}

func registrationError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "devices_name_key" {
		return app.ErrDeviceConflict
	}
	return err
}

func (d *PostgreSQL) AuthenticateDevice(ctx context.Context, tokenHash []byte) (contracts.Device, error) {
	var device contracts.Device
	err := d.pool.QueryRow(ctx, `
		SELECT d.id, d.name, d.status, d.created_at
		FROM devices d
		JOIN device_credentials c ON c.device_id = d.id
		WHERE c.token_hash = $1
		  AND c.status = 'active'
		  AND d.status = 'active'
		  AND c.revoked_at IS NULL
		LIMIT 1`,
		tokenHash,
	).Scan(&device.ID, &device.Name, &device.Status, &device.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Device{}, app.ErrInvalidDevice
	}
	if err != nil {
		return contracts.Device{}, err
	}
	return device, nil
}

func (d *PostgreSQL) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return d.pool.Ping(ctx)
}
