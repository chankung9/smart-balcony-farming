package config

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestDatabaseURLRequired(t *testing.T) {
	for _, value := range []string{"", " \t "} {
		t.Setenv("DATABASE_URL", value)
		if _, err := Load(); err == nil {
			t.Fatal("missing DATABASE_URL was accepted")
		}
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/example")
	hash, err := bcrypt.GenerateFromPassword([]byte("test-admin-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_USERNAME", "administrator")
	t.Setenv("ADMIN_PASSWORD_HASH", string(hash))
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "postgres://localhost/example" {
		t.Fatal("configured DATABASE_URL was not preserved")
	}
}
