package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/persistence/db"
)

func TestBoundStartupMigratesLegacySchemaInPlace(t *testing.T) {
	stateDir, cfg := sqliteRuntime(t)
	requireRuntimeSuccess(t, startDatabase(t, stateDir, cfg))
	binding := readRuntimeBinding(t, stateDir)

	// Build the pre-codex-removal shape the live PVC carries: schema version
	// 2, a notification_preferences table whose removed agent columns are
	// NOT NULL, and one stored preference.
	userKey := strings.Repeat("a", 64)
	store := openRuntimeStore(t, cfg, false)
	for _, statement := range []string{
		"DROP TABLE notification_preferences",
		"CREATE TABLE notification_preferences (position integer PRIMARY KEY AUTOINCREMENT, user_key text NOT NULL, connection_definition_id text NOT NULL, tmux_session_name text NOT NULL, enabled numeric NOT NULL, running_to_relax numeric NOT NULL, running_to_error numeric NOT NULL, updated_at text NOT NULL)",
		"CREATE UNIQUE INDEX idx_notification_preference ON notification_preferences (user_key, connection_definition_id, tmux_session_name)",
		"DELETE FROM schema_migrations WHERE version = 3",
	} {
		requireRuntimeSuccess(t, store.DB.Exec(statement).Error)
	}
	requireRuntimeSuccess(t, store.DB.Exec("INSERT INTO notification_preferences (user_key, connection_definition_id, tmux_session_name, enabled, running_to_relax, running_to_error, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		userKey, "definition-1", "work", 1, 1, 1, `"2027-01-01T00:00:00Z"`).Error)
	requireRuntimeSuccess(t, store.Close())

	// A bound state directory must start on the legacy schema, migrating it
	// in place through the deployed serving path.
	requireRuntimeSuccess(t, startDatabase(t, stateDir, cfg))
	assertRuntimeBinding(t, stateDir, binding)

	upgraded := openRuntimeStore(t, cfg, false)
	type columnInfo struct {
		Name string
	}
	var columns []columnInfo
	requireRuntimeSuccess(t, upgraded.DB.Raw("SELECT name FROM pragma_table_info('notification_preferences')").Scan(&columns).Error)
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, column.Name)
	}
	for _, legacy := range []string{"running_to_relax", "running_to_error"} {
		if slices.Contains(names, legacy) {
			t.Fatalf("legacy notification preference column %q survived serving startup: %v", legacy, names)
		}
	}
	var version int64
	requireRuntimeSuccess(t, upgraded.DB.Raw("SELECT count(*) FROM schema_migrations").Scan(&version).Error)
	if version != 3 {
		t.Fatalf("schema version after serving startup = %d, want 3", version)
	}
	values, err := upgraded.ListNotificationPreferences(t.Context(), userKey)
	requireRuntimeSuccess(t, err)
	if len(values) != 1 || values[0].ConnectionDefinitionID != "definition-1" || !values[0].Enabled {
		t.Fatalf("stored preference not preserved by in-place migration: %+v", values)
	}
	// A new preference write now succeeds, and survives a reload.
	fresh := values[0]
	fresh.ConnectionDefinitionID = "definition-2"
	if _, err := upgraded.UpsertNotificationPreference(t.Context(), fresh); err != nil {
		t.Fatalf("preference write after serving migration: %v", err)
	}
	requireRuntimeSuccess(t, upgraded.Close())

	reloaded := openRuntimeStore(t, cfg, false)
	values, err = reloaded.ListNotificationPreferences(t.Context(), userKey)
	requireRuntimeSuccess(t, err)
	if len(values) != 2 {
		t.Fatalf("preferences after reload = %+v", values)
	}
	requireRuntimeSuccess(t, reloaded.Close())
	requireRuntimeSuccess(t, startDatabase(t, stateDir, cfg))
}

func TestBoundStartupRefusesUnsupportedLegacySchemaWithoutWriting(t *testing.T) {
	stateDir, cfg := sqliteRuntime(t)
	requireRuntimeSuccess(t, startDatabase(t, stateDir, cfg))
	binding := readRuntimeBinding(t, stateDir)
	store := openRuntimeStore(t, cfg, false)
	requireRuntimeSuccess(t, store.DB.Exec("INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)", 4, time.Now()).Error)
	requireRuntimeSuccess(t, store.Close())
	before := readRuntimeFile(t, cfg.SQLitePath)

	err := startDatabase(t, stateDir, cfg)
	if !errors.Is(err, db.ErrSchemaUnsupported) {
		t.Fatalf("startup on a newer schema: %v", err)
	}
	if !bytes.Equal(before, readRuntimeFile(t, cfg.SQLitePath)) {
		t.Fatal("refused startup wrote to the database")
	}
	assertRuntimeBinding(t, stateDir, binding)
}
