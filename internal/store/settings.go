package store

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm/clause"
)

// Setting is one of the server's own settings that administrators change while it runs, by key,
// as JSON; what the server is started with stays in its configuration file.
type Setting struct {
	Key   string `gorm:"primaryKey"`
	Value string
}

// Setting reads the setting at key into v, leaving v as it is when there is none.
func (s *Store) Setting(key string, v any) error {
	row, err := first[Setting](s.db.Where("key = ?", key))
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(row.Value), v)
}

// SetSetting saves v as the setting at key.
func (s *Store) SetSetting(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&Setting{Key: key, Value: string(b)}).Error
}
