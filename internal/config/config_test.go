package config

import "testing"

func TestDatabaseURLRequired(t *testing.T) {
	for _, value := range []string{"", " \t "} {
		t.Setenv("DATABASE_URL", value)
		if _, err := Load(); err == nil {
			t.Fatal("missing DATABASE_URL was accepted")
		}
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/example")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "postgres://localhost/example" {
		t.Fatal("configured DATABASE_URL was not preserved")
	}
}
