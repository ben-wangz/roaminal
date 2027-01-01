package db

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

// rewindToLegacySchema rewrites a freshly migrated database into the
// pre-codex-removal schema: version 2, a notification_preferences table whose
// removed agent columns are NOT NULL (the live legacy PVC shape), and the
// given stored preference so tests can prove the upgrade preserves rows.
func rewindToLegacySchema(t *testing.T, s *Store, stored domain.NotificationPreference) {
	t.Helper()
	rewindPreferencesToLegacy(t, s, stored)
	if err := s.DB.Exec("DELETE FROM schema_migrations WHERE version = ?", 3).Error; err != nil {
		t.Fatal(err)
	}
}

func TestSQLiteOpenUpgradeableServesLegacySchema2(t *testing.T) {
	c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
	ctx := context.Background()
	first, err := Open(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	stored := preferenceFixture(1)
	stored.Enabled = false
	if _, err := first.UpsertNotificationPreference(ctx, stored); err != nil {
		t.Fatal(err)
	}
	rewindToLegacySchema(t, first, stored)
	if _, err := first.UpsertNotificationPreference(ctx, preferenceFixture(3)); err == nil {
		t.Fatal("legacy schema unexpectedly accepted a current insert")
	}
	_ = first.Close()

	// The serving path opens the bound legacy database, sees version 2, and
	// brings it to the current version in place.
	upgraded, err := OpenUpgradeable(ctx, c)
	if err != nil {
		t.Fatalf("serving open refused a supported legacy schema: %v", err)
	}
	if _, err := upgraded.Installation(ctx); err != nil {
		t.Fatalf("legacy schema has no installation identity to verify: %v", err)
	}
	if err := upgraded.ApplyPendingMigrations(ctx); err != nil {
		t.Fatalf("in-place migration on serving open: %v", err)
	}
	defer upgraded.Close()
	assertLegacyPreferenceMigration(t, upgraded, stored)

	// A second serving open is a no-op and keeps every row.
	again, err := OpenUpgradeable(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.ApplyPendingMigrations(ctx); err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	values, err := again.ListNotificationPreferences(ctx, stored.UserKey)
	if err != nil || len(values) != 2 {
		t.Fatalf("preferences after second serving open = %+v, err = %v", values, err)
	}
}

func TestSQLiteOpenUpgradeableRefusesSchema1(t *testing.T) {
	c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
	ctx := context.Background()
	first, err := Open(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Schema v1 predates the installation record: no application tables yet.
	for _, table := range []string{"database_installation", "message_state", "messages", "push_subscriptions",
		"notification_preferences", "repository_locks", "connection_instances", "terminal_snapshots",
		"connection_instance_audit", "connection_options", "definition_mutation_intent", "upload_jobs",
		"workspace_layouts"} {
		if err := first.DB.Exec("DROP TABLE " + table).Error; err != nil {
			t.Fatalf("drop %s: %v", table, err)
		}
	}
	if err := first.DB.Exec("DELETE FROM schema_migrations WHERE version >= 2").Error; err != nil {
		t.Fatal(err)
	}
	if err := first.DB.Exec("ALTER TABLE auth_sessions DROP COLUMN submicroseconds").Error; err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	before, err := os.ReadFile(c.SQLitePath)
	if err != nil {
		t.Fatal(err)
	}
	// The serving path verifies an installation identity before migrating. A
	// schema-v1 database has none, so it is refused and left byte-identical.
	if _, err := OpenUpgradeable(ctx, c); !errors.Is(err, ErrSchemaUnsupported) {
		t.Fatalf("serving open on schema v1: %v", err)
	}
	after, err := os.ReadFile(c.SQLitePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("refused schema-v1 database was modified")
	}
}

func TestSQLiteOpenUpgradeableRefusesUnsupportedSchemas(t *testing.T) {
	ctx := context.Background()
	t.Run("newer version", func(t *testing.T) {
		c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
		s, err := Open(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Exec("INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)", schemaVersion+1, time.Now()).Error; err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		if _, err := OpenUpgradeable(ctx, c); !errors.Is(err, ErrSchemaUnsupported) {
			t.Fatalf("opened a newer schema: %v", err)
		}
	})
	t.Run("missing table", func(t *testing.T) {
		c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
		s, err := Open(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Migrator().DropTable(&messageRow{}); err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		if _, err := OpenUpgradeable(ctx, c); !errors.Is(err, ErrSchemaUnsupported) {
			t.Fatalf("opened an incomplete schema: %v", err)
		}
	})
	t.Run("missing database", func(t *testing.T) {
		c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
		if _, err := OpenUpgradeable(ctx, c); err == nil {
			t.Fatal("serving open created a missing database")
		}
		if _, err := os.Lstat(c.SQLitePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("serving open created the SQLite file: %v", err)
		}
	})
}

func TestPostgresOpenUpgradeableServesLegacySchema2(t *testing.T) {
	s, c := postgresStore(t)
	ctx := context.Background()
	stored := preferenceFixture(1)
	stored.Enabled = false
	if _, err := s.UpsertNotificationPreference(ctx, stored); err != nil {
		t.Fatal(err)
	}
	rewindToLegacySchema(t, s, stored)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenUpgradeable(ctx, c)
	if err != nil {
		t.Fatalf("serving open refused a supported legacy PostgreSQL schema: %v", err)
	}
	if _, err := upgraded.Installation(ctx); err != nil {
		t.Fatal(err)
	}
	if err := upgraded.ApplyPendingMigrations(ctx); err != nil {
		t.Fatalf("in-place PostgreSQL migration on serving open: %v", err)
	}
	defer upgraded.Close()
	assertLegacyPreferenceMigration(t, upgraded, stored)
}
