package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRevokingActorDuringRoleWriteCannotCommitStaleAuthority(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		s, err := openSQLiteFixture(t, filepath.Join(t.TempDir(), "rbac.db"))
		if err != nil { t.Fatal(err) }
		defer s.Close()
		testRevokingActorDuringRoleWrite(t, s)
	})
	t.Run("postgres", func(t *testing.T) {
		db, dsn := postgresFixture(t)
		provider, err := postgresProvider(db)
		if err != nil { t.Fatal(err) }
		if _, err := provider.Up(context.Background()); err != nil { t.Fatal(err) }
		s, err := Open(context.Background(), Options{Driver: Postgres, DSN: dsn})
		if err != nil { t.Fatal(err) }
		defer s.Close()
		testRevokingActorDuringRoleWrite(t, s)
	})
}

func testRevokingActorDuringRoleWrite(t *testing.T, s *Storage) {
	t.Helper()
	ctx := t.Context()
	local := AccessContext{AuthDisabled: true}
	role, err := s.CreateRole(ctx, local, RoleInput{Name: "Delegated creator", Permissions: []string{"role:create"}})
	if err != nil {
		t.Fatal(err)
	}
	const email = "delegate@example.test"
	if _, err := s.UpsertUser(ctx, email, "Delegate", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AssignUserRole(ctx, local, email, role.ID); err != nil {
		t.Fatal(err)
	}
	revoke, err := s.beginWrite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = revoke.Rollback() }()
	if _, err := revoke.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, role.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.CreateRole(ctx, AccessContext{Email: email}, RoleInput{Name: "Must not exist", Permissions: []string{}})
		result <- err
	}()
	if s.db.driver == Postgres {
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ticker := time.NewTicker(10*time.Millisecond)
		defer ticker.Stop()
		for {
			var waiting bool
			if err := s.db.QueryRowContext(waitCtx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND classid=0 AND objid=417672133 AND NOT granted)`).Scan(&waiting); err != nil { t.Fatal(err) }
			if waiting { break }
			select {
			case err := <-result: t.Fatalf("role write returned before lock wait: %v", err)
			case <-waitCtx.Done(): t.Fatal("timed out waiting for advisory lock")
			case <-ticker.C:
			}
		}
	}
	revokeErr := revoke.Commit()
	if revokeErr != nil {
		_ = revoke.Rollback()
	}
	writeErr := <-result
	if revokeErr != nil {
		t.Fatal(revokeErr)
	}
	if !errors.Is(writeErr, ErrForbidden) {
		t.Fatalf("writer must authorize against committed revocation: %v", writeErr)
	}
	roles, err := s.GetRoles(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		if role.Name == "Must not exist" {
			t.Fatal("role committed under revoked authority")
		}
	}
}
