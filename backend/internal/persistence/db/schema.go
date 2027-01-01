package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const schemaVersion = 3

type schemaMigration struct {
	Version   int       `gorm:"primaryKey;autoIncrement:false"`
	AppliedAt time.Time `gorm:"not null"`
}

func (schemaMigration) TableName() string { return "schema_migrations" }

type enrollmentRow struct {
	Key                  string `gorm:"primaryKey;size:32"`
	FormatVersion        int    `gorm:"not null"`
	EnrollmentID         string `gorm:"not null;size:64"`
	Secret               string `gorm:"not null;size:256"`
	LastAcceptedTimeStep int64  `gorm:"not null"`
}

func (enrollmentRow) TableName() string { return "totp_enrollment" }

type authRow struct {
	ID                  string    `gorm:"primaryKey;size:64"`
	PasswordFingerprint string    `gorm:"not null"`
	EnrollmentID        string    `gorm:"not null;size:64"`
	RefreshTokenHash    string    `gorm:"not null"`
	CreatedAt           time.Time `gorm:"not null"`
	LastSeenAt          time.Time `gorm:"not null"`
	RefreshExpiresAt    time.Time `gorm:"not null"`
	RotatedAt           time.Time `gorm:"not null"`
	UserAgent           string    `gorm:"not null"`
	Submicroseconds     int64     `gorm:"not null;default:0"`
}

func (authRow) TableName() string { return "auth_sessions" }

func applicationModels() []any {
	models := []any{&repositoryLock{}, &installationRow{}}
	models = append(models, workspaceUploadModels()...)
	models = append(models, instanceModels()...)
	models = append(models, messageNotificationModels()...)
	return append(models, optionModels()...)
}

func (s *Store) migrate(ctx context.Context) error {
	migrate := func() error {
		return s.DB.WithContext(ctx).Transaction(migrateSchema, repositoryTxOptions(s.DB)...)
	}
	err := migrate()
	// Two PostgreSQL transactions can both see a missing migration table.
	// The catalog rejects one creation; restart that entire transaction so
	// it can lock the now-committed version row. No DDL is retried in place.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "42P07" || pgErr.Code == "23505") {
		err = migrate()
	}
	if err != nil {
		return ErrSchemaUnsupported
	}
	return nil
}

// ApplyPendingMigrations brings a database accepted by OpenUpgradeable to the
// current schema version by running the shared numbered migration path in
// place. It is a no-op when the schema is already current. Callers must have
// verified the installation identity of the bound database first; this method
// never creates a database or a schema_migrations table, and a database without
// an installation identity (schema v1) is left untouched.
func (s *Store) ApplyPendingMigrations(ctx context.Context) error {
	return s.migrate(ctx)
}

func migrateSchema(tx *gorm.DB) error {
	m := tx.Migrator()
	if !m.HasTable(&schemaMigration{}) {
		if m.HasTable(&enrollmentRow{}) || m.HasTable(&authRow{}) {
			return errors.New("unversioned authentication schema")
		}
		if err := m.CreateTable(&schemaMigration{}, &enrollmentRow{}, &authRow{}); err != nil {
			return err
		}
		if err := recordSchemaVersion(tx, 1); err != nil {
			return err
		}
	}
	var first schemaMigration
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&first, "version = ?", 1).Error; err != nil {
		return err
	}
	version, err := installedSchemaVersion(tx)
	if err != nil {
		return err
	}
	if !m.HasTable(&enrollmentRow{}) || !m.HasTable(&authRow{}) {
		return errors.New("incomplete authentication schema")
	}
	if version == 1 {
		if err := migrateApplicationTables(tx); err != nil {
			return err
		}
		version = 2
	}
	if version == 2 {
		if err := migrateNotificationPreferences(tx); err != nil {
			return err
		}
	}
	return checkApplicationSchema(tx)
}

func installedSchemaVersion(query *gorm.DB) (int, error) {
	var versions []schemaMigration
	if err := query.Order("version").Limit(schemaVersion + 1).Find(&versions).Error; err != nil {
		return 0, err
	}
	for i, v := range versions {
		if v.Version != i+1 || v.Version > schemaVersion {
			return 0, errors.New("unsupported or incomplete database schema")
		}
	}
	return len(versions), nil
}

func checkSchema(query *gorm.DB) error {
	version, err := installedSchemaVersion(query)
	if err != nil || version != schemaVersion || checkApplicationSchema(query) != nil {
		return errors.New("database must already exist with a supported schema")
	}
	return nil
}

func checkApplicationSchema(query *gorm.DB) error {
	m := query.Migrator()
	if !m.HasTable(&enrollmentRow{}) || !m.HasColumn(&authRow{}, "Submicroseconds") {
		return errors.New("incomplete authentication schema")
	}
	for _, model := range applicationModels() {
		if !m.HasTable(model) {
			return errors.New("incomplete application schema")
		}
	}
	_, err := readInstallation(query)
	return err
}

func migrateApplicationTables(tx *gorm.DB) error {
	m := tx.Migrator()
	models := applicationModels()
	for _, model := range models {
		if m.HasTable(model) {
			return errors.New("unversioned application table")
		}
	}
	if !m.HasColumn(&authRow{}, "Submicroseconds") {
		if err := m.AddColumn(&authRow{}, "Submicroseconds"); err != nil {
			return err
		}
	}
	if err := m.CreateTable(models...); err != nil {
		return err
	}
	if err := seedRepositoryLocks(tx); err != nil {
		return err
	}
	if err := seedMessageNotifications(tx); err != nil {
		return err
	}
	if err := seedInstallation(tx); err != nil {
		return err
	}
	return recordSchemaVersion(tx, 2)
}

// migrateNotificationPreferences (schema 2 -> 3) drops the legacy agent
// progress columns from notification_preferences. Releases before the agent
// hook removal wrote running_to_relax and running_to_error as NOT NULL with
// no default and then stopped mapping them; every later insert failed its
// NOT NULL constraint. The columns carry dead data only, so the migration
// drops them when present and leaves existing rows untouched. It is
// idempotent: a fresh database, or one already migrated by hand, simply
// advances the version.
//
// Column existence is read from the SQLite catalog directly: GORM's SQLite
// migrator resolves a field name that is no longer a struct field as a raw
// column name, which it does not match against snake_case identifiers.
func migrateNotificationPreferences(tx *gorm.DB) error {
	for _, column := range legacyNotificationPreferenceColumns {
		exists, err := hasLegacyPreferenceColumn(tx, column)
		if err != nil {
			return err
		}
		if exists {
			if err := tx.Exec("ALTER TABLE notification_preferences DROP COLUMN " + column).Error; err != nil {
				return err
			}
		}
	}
	return recordSchemaVersion(tx, 3)
}

func hasLegacyPreferenceColumn(tx *gorm.DB, column string) (bool, error) {
	if tx.Dialector.Name() != "sqlite" {
		return tx.Migrator().HasColumn(&notificationPreferenceRow{}, column), nil
	}
	var columns []struct{ Name string }
	if err := tx.Raw("SELECT name FROM pragma_table_info('notification_preferences')").Scan(&columns).Error; err != nil {
		return false, err
	}
	for _, existing := range columns {
		if existing.Name == column {
			return true, nil
		}
	}
	return false, nil
}

// legacyNotificationPreferenceColumns are the removed agent progress flags
// that legacy notification_preferences tables still declare as NOT NULL.
var legacyNotificationPreferenceColumns = []string{"running_to_relax", "running_to_error"}

func recordSchemaVersion(tx *gorm.DB, version int) error {
	return tx.Create(&schemaMigration{Version: version, AppliedAt: time.Now().UTC()}).Error
}
