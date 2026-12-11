package files

import (
	"context"

	"connectrpc.com/connect/v2"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// setting is a row of module_settings, the table the modules package keeps whether each module is on in
// (its own setting type). The files module keeps its one switch there too, under a name no module has,
// rather than in a table of its own.
type setting struct {
	Name    string `gorm:"primaryKey"`
	Enabled bool
}

func (setting) TableName() string { return "module_settings" }

// outsideSetting names FilesSettings.outside in module_settings.
const outsideSetting = "files.outside"

// loadOutside is whether viewing outside threads' folders was turned on; off until it is. The modules
// package made the table before any module starts.
func loadOutside(db *gorm.DB) (bool, error) {
	if db == nil {
		return false, nil
	}
	var r setting
	err := db.Limit(1).Find(&r, "name = ?", outsideSetting).Error
	return r.Enabled, err
}

func (s *service) GetFilesSettings(ctx context.Context, _ *inabav1.GetFilesSettingsRequest) (*inabav1.FilesSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	return &inabav1.FilesSettings{Outside: s.outside.Load()}, nil
}

func (s *service) SaveFilesSettings(ctx context.Context, req *inabav1.FilesSettings) (*inabav1.FilesSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	if s.db != nil {
		if err := s.db.Save(&setting{Name: outsideSetting, Enabled: req.Outside}).Error; err != nil {
			return nil, connect.NewError(connect.CodeInternal, "could not save the files settings: "+err.Error())
		}
	}
	s.outside.Store(req.Outside)
	return &inabav1.FilesSettings{Outside: req.Outside}, nil
}
