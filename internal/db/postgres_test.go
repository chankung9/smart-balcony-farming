package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"smart-balcony-farming/internal/app"
)

func TestRegistrationError(t *testing.T) {
	duplicate := &pgconn.PgError{Code: "23505", ConstraintName: "devices_name_key"}
	if !errors.Is(registrationError(fmt.Errorf("insert: %w", duplicate)), app.ErrDeviceConflict) {
		t.Fatal("duplicate device name was not classified as a conflict")
	}
	for _, err := range []error{
		&pgconn.PgError{Code: "23505", ConstraintName: "device_credentials_token_hash_key"},
		&pgconn.PgError{Code: "23503", ConstraintName: "devices_name_key"},
		errors.New("database unavailable"),
	} {
		if got := registrationError(err); got != err {
			t.Fatalf("unexpected error classification: %v", got)
		}
	}
}
