package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/awang-karisma/warehouse-parser/pkg/storage"
)

func TestDatabaseStartupFailure(t *testing.T) {
	if mode := os.Getenv("WAREHOUSE_STARTUP_CHILD"); mode != "" {
		os.Args = []string{os.Args[0]}
		if mode == "up" {
			os.Args = append(os.Args, "db", "up")
		}
		main()
		return
	}
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.db")
	if _, _, err := storage.RunMigration(t.Context(), storage.Options{Driver: storage.SQLite, Path: valid}, "up", 0); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("invalid sqlite"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "nested", "new.db")
	run := func(mode, driver, path, dsn string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDatabaseStartupFailure$")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "WAREHOUSE_STARTUP_CHILD="+mode, "DB_DRIVER="+driver, "DB_PATH="+path, "DATABASE_URL="+dsn, "JWT_SECRET=test-secret", "GOOGLE_CLIENT_ID=", "POSTHOG_API_KEY=", "VITE_POSTHOG_KEY=")
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("child timed out: %s", out)
		}
		if strings.Contains(string(out), "Starting HTTP server") || strings.Contains(string(out), "Starting background sync worker") {
			t.Fatalf("server started: %s", out)
		}
		return string(out), err
	}
	out, err := run("serve", "postgres", valid, "postgres://test:sentinel-password@127.0.0.1:1/test?sslmode=disable&connect_timeout=2")
	if err == nil || !strings.Contains(out, "PostgreSQL") || strings.Contains(out, "sentinel-password") {
		t.Fatalf("postgres failure: %v %s", err, out)
	}
	out, err = run("serve", "sqlite", corrupt, "")
	if err == nil || !strings.Contains(out, corrupt) || !strings.Contains(out, "integrity") {
		t.Fatalf("corrupt failure: %v %s", err, out)
	}
	b, err := os.ReadFile(corrupt)
	if err != nil || string(b) != "invalid sqlite" {
		t.Fatalf("corrupt file changed: %v", err)
	}
	out, err = run("serve", "sqlite", missing, "")
	if err == nil || !strings.Contains(out, "warehouse-server db up") {
		t.Fatalf("missing failure: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !os.IsNotExist(err) {
		t.Fatalf("parent created: %v", err)
	}
	out, err = run("up", "sqlite", missing, "")
	if err != nil || !strings.Contains(out, "sqlite schema: 2/2") {
		t.Fatalf("offline up: %v %s", err, out)
	}
	s, err := storage.Open(t.Context(), storage.Options{Driver: storage.SQLite, Path: missing})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
}
