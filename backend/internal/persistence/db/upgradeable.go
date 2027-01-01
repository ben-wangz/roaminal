package db

import (
	"gorm.io/gorm"
)

// verifyUpgradeableSchema checks that a database accepted by the serving path
// is either already current, or an older supported version that can be
// migrated in place. Schema v1 has no installation identity and is refused;
// v2 carries the installation record the serving path verifies before any
// migration runs. A newer, damaged, or incomplete schema is refused without
// touching the database.
func verifyUpgradeableSchema(query *gorm.DB) error {
	m := query.Migrator()
	if !m.HasTable(&schemaMigration{}) || !m.HasTable(&enrollmentRow{}) || !m.HasTable(&authRow{}) {
		return ErrSchemaUnsupported
	}
	version, err := installedSchemaVersion(query)
	if err != nil || version > schemaVersion {
		return ErrSchemaUnsupported
	}
	if version == schemaVersion {
		if checkApplicationSchema(query) != nil {
			return ErrSchemaUnsupported
		}
		return nil
	}
	if version != 2 {
		return ErrSchemaUnsupported
	}
	for _, model := range applicationModels() {
		if !m.HasTable(model) {
			return ErrSchemaUnsupported
		}
	}
	if _, err := readInstallation(query); err != nil {
		return ErrSchemaUnsupported
	}
	return nil
}
