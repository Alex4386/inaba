package module

import (
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

// settingsRow is a module's settings, kept as one row of a table of its own.
type settingsRow struct {
	ID   string `gorm:"primaryKey"`
	Data []byte
}

const settingsID = "settings"

// LoadSettings reads a module's settings from its table into set, and whether any were
// saved: settings whose defaults are not their zero value need to know, since what is
// saved may marshal to no bytes. With no database, nothing is saved.
func LoadSettings(db *gorm.DB, table string, set proto.Message) (saved bool, err error) {
	if db == nil {
		return false, nil
	}
	if err := db.Table(table).AutoMigrate(&settingsRow{}); err != nil {
		return false, err
	}
	var r settingsRow
	if err := db.Table(table).Limit(1).Find(&r, "id = ?", settingsID).Error; err != nil {
		return false, err
	}
	if r.ID == "" {
		return false, nil
	}
	return true, proto.Unmarshal(r.Data, set)
}

// SaveSettings writes a module's settings to its table, which LoadSettings made. With no
// database, it keeps nothing.
func SaveSettings(db *gorm.DB, table string, set proto.Message) error {
	if db == nil {
		return nil
	}
	data, err := proto.Marshal(set)
	if err != nil {
		return err
	}
	return db.Table(table).Save(&settingsRow{ID: settingsID, Data: data}).Error
}
