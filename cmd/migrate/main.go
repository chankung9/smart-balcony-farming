package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: migrate <up|down|status>")
		os.Exit(2)
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if strings.TrimSpace(databaseURL) == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(2)
	}
	migrations, err := migrate.New("file://migrations", databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open migrations: %v\n", err)
		os.Exit(1)
	}
	defer migrations.Close()

	switch os.Args[1] {
	case "up":
		err = migrations.Up()
	case "down":
		err = migrations.Steps(-1)
	case "status":
		version, dirty, err := migrations.Version()
		if err != nil && err != migrate.ErrNilVersion {
			fmt.Fprintf(os.Stderr, "read migration status: %v\n", err)
			os.Exit(1)
		}
		if err == migrate.ErrNilVersion {
			fmt.Println("version=none dirty=false")
			return
		}
		fmt.Printf("version=%d dirty=%t\n", version, dirty)
		return
	default:
		fmt.Fprintln(os.Stderr, "usage: migrate <up|down|status>")
		os.Exit(2)
	}
	if err != nil && err != migrate.ErrNoChange {
		fmt.Fprintf(os.Stderr, "migration failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("migration command completed")
}
