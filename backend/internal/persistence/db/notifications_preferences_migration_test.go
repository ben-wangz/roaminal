package db

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

// legacyPreferenceSchema is the notification_preferences table as created by
// releases that still had the agent-hook progress flags. running_to_relax and
// running_to_error are NOT NULL with no default, so rows inserted by the
// current repository fail unless startup migration removes them.
const legacyPreferenceSchema = "CREATE TABLE `notification_preferences` (`position` integer PRIMARY KEY AUTOINCREMENT,`user_key` text NOT NULL,`connection_definition_id` text NOT NULL,`tmux_session_name` text NOT NULL,`enabled` numeric NOT NULL,`running_to_relax` numeric NOT NULL,`running_to_error` numeric NOT NULL,`updated_at` text NOT NULL)"

const legacyPreferenceIndex = "CREATE UNIQUE INDEX `idx_notification_preference` ON `notification_preferences`(`user_key`,`connection_definition_id`,`tmux_session_name`)"

// legacyPreferenceRow inserts one preference using the legacy table shape,
// carrying the removed agent flags as the old code wrote them.
const legacyPreferenceRow = "INSERT INTO notification_preferences (user_key, connection_definition_id, tmux_session_name, enabled, running_to_relax, running_to_error, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)"

// rewindPreferencesToLegacy rewrites a freshly migrated database back to the
// schema-2 notification_preferences shape with the two removed agent columns
// restored as NOT NULL, plus the given stored preference. Existing rows are
// preserved so the test can prove migration neither loses nor resets them.
// PostgreSQL legacy tables were built by GORM from the old struct, so their
// DDL differs from SQLite's; the migration itself is dialect-neutral.
func rewindPreferencesToLegacy(t *testing.T, s *Store, seed domain.NotificationPreference) {
	t.Helper()
	if err := s.DB.Exec("DROP TABLE notification_preferences").Error; err != nil {
		t.Fatal(err)
	}
	if s.DB.Dialector.Name() == "sqlite" {
		if err := s.DB.Exec(legacyPreferenceSchema).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Exec(legacyPreferenceIndex).Error; err != nil {
			t.Fatal(err)
		}
	} else {
		if err := s.DB.Exec("CREATE TABLE notification_preferences (position bigserial PRIMARY KEY, user_key text NOT NULL, connection_definition_id text NOT NULL, tmux_session_name text NOT NULL, enabled boolean NOT NULL, running_to_relax boolean NOT NULL, running_to_error boolean NOT NULL, updated_at text NOT NULL)").Error; err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Exec("CREATE UNIQUE INDEX idx_notification_preference ON notification_preferences (user_key, connection_definition_id, tmux_session_name)").Error; err != nil {
			t.Fatal(err)
		}
	}
	updated, err := json.Marshal(seed.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	// SQLite stores the flags as numeric, PostgreSQL as boolean.
	var flag any = 1
	if s.DB.Dialector.Name() != "sqlite" {
		flag = true
	}
	if err := s.DB.Exec(legacyPreferenceRow, seed.UserKey, seed.ConnectionDefinitionID, seed.TmuxSessionName, seed.Enabled, flag, flag, string(updated)).Error; err != nil {
		t.Fatal(err)
	}
	// The migration that removed the agent columns is the one to replay.
	if err := s.DB.Exec("DELETE FROM schema_migrations WHERE version = ?", 3).Error; err != nil {
		t.Fatal(err)
	}
}

func assertLegacyPreferenceMigration(t *testing.T, s *Store, stored domain.NotificationPreference) {
	t.Helper()
	ctx := context.Background()
	// The existing row survived and keeps its stored values, including the
	// disabled flag and stored timestamp sub-second precision.
	got, exists, err := s.GetNotificationPreference(ctx, stored.UserKey, stored.ConnectionDefinitionID, stored.TmuxSessionName)
	if err != nil || !exists || got != stored {
		t.Fatalf("existing preference after migration = %+v exists=%t err=%v, want %+v", got, exists, err, stored)
	}
	// New inserts through the current repository path now succeed.
	fresh := preferenceFixture(2)
	if _, err := s.UpsertNotificationPreference(ctx, fresh); err != nil {
		t.Fatalf("preference insert on migrated legacy schema: %v", err)
	}
	updated := stored
	updated.Enabled = true
	updated.UpdatedAt = updated.UpdatedAt.Add(time.Minute)
	if _, err := s.UpsertNotificationPreference(ctx, updated); err != nil {
		t.Fatalf("preference update on migrated legacy schema: %v", err)
	}
	values, err := s.ListNotificationPreferences(ctx, stored.UserKey)
	if err != nil || len(values) != 2 || values[0] != updated || values[1] != fresh {
		t.Fatalf("preferences after migration = %+v, err = %v", values, err)
	}
	// The removed agent columns are gone and the schema version advanced.
	for _, column := range legacyNotificationPreferenceColumns {
		if exists, err := hasLegacyPreferenceColumn(s.DB, column); err != nil || exists {
			t.Fatalf("legacy column %q survived migration: exists=%t err=%v", column, exists, err)
		}
	}
	version, err := installedSchemaVersion(s.DB)
	if err != nil || version != schemaVersion {
		t.Fatalf("schema version after migration = %d, err = %v, want %d", version, err, schemaVersion)
	}
}

func TestSQLiteLegacyNotificationPreferenceSchemaMigrates(t *testing.T) {
	c := Config{Driver: SQLite, SQLitePath: filepath.Join(t.TempDir(), "private", "roaminal.sqlite3")}
	ctx := context.Background()

	// Build a legacy database: fresh schema 3, then rewind the preference
	// table to schema 2 (with the NOT NULL agent columns) and its version row.
	first, err := Open(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	stored := preferenceFixture(1)
	stored.Enabled = false
	stored.UpdatedAt = stored.UpdatedAt.Add(123 * time.Nanosecond)
	if _, err := first.UpsertNotificationPreference(ctx, stored); err != nil {
		t.Fatal(err)
	}
	rewindPreferencesToLegacy(t, first, stored)
	// Before migration the insert path fails with the legacy NOT NULL error.
	if _, err := first.UpsertNotificationPreference(ctx, preferenceFixture(3)); err == nil {
		t.Fatal("legacy schema unexpectedly accepted a current insert")
	}
	_ = first.Close()

	// Reopen runs the automatic startup migration on the legacy table.
	reopened, err := Open(ctx, c)
	if err != nil {
		t.Fatalf("legacy database migration failed: %v", err)
	}
	defer reopened.Close()
	assertLegacyPreferenceMigration(t, reopened, stored)

	// A second open must not change anything or fail: the migration is
	// idempotent once the version row is recorded.
	again, err := Open(ctx, c)
	if err != nil {
		t.Fatalf("reopening migrated database: %v", err)
	}
	defer again.Close()
	values, err := again.ListNotificationPreferences(ctx, stored.UserKey)
	if err != nil || len(values) != 2 {
		t.Fatalf("preferences after second open = %+v, err = %v", values, err)
	}
}

func TestPostgresLegacyNotificationPreferenceSchemaMigrates(t *testing.T) {
	s, c := postgresStore(t)
	ctx := context.Background()
	stored := preferenceFixture(1)
	stored.Enabled = false
	stored.UpdatedAt = stored.UpdatedAt.Add(123 * time.Nanosecond)
	if _, err := s.UpsertNotificationPreference(ctx, stored); err != nil {
		t.Fatal(err)
	}
	rewindPreferencesToLegacy(t, s, stored)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, c)
	if err != nil {
		t.Fatalf("legacy PostgreSQL migration failed: %v", err)
	}
	defer reopened.Close()
	assertLegacyPreferenceMigration(t, reopened, stored)
}

func TestSQLiteNotificationPreferenceMigrationIsNoOpOnModernSchema(t *testing.T) {
	s, _ := sqliteStore(t)
	for _, column := range legacyNotificationPreferenceColumns {
		if exists, err := hasLegacyPreferenceColumn(s.DB, column); err != nil || exists {
			t.Fatalf("fresh schema legacy column %q: exists=%t err=%v", column, exists, err)
		}
	}
	// A manual re-run of the migration step (partial hand-migration: version
	// row not yet recorded) must succeed without a legacy column present.
	if err := s.DB.Exec("DELETE FROM schema_migrations WHERE version = ?", 3).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Transaction(migrateNotificationPreferences); err != nil {
		t.Fatalf("migration on modern schema: %v", err)
	}
	version, err := installedSchemaVersion(s.DB)
	if err != nil || version != schemaVersion {
		t.Fatalf("schema version after re-run = %d, err = %v", version, err)
	}
}
