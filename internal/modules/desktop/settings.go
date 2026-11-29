package desktop

import (
	"context"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// settingsRow keeps the host's desktop settings, one row.
type settingsRow struct {
	ID   string `gorm:"primaryKey"`
	Data []byte
}

func (settingsRow) TableName() string { return "desktop_settings" }

// loadSettings is the saved settings; with none saved, agents do not get the desktop.
func loadSettings(db *gorm.DB) (*inabav1.DesktopSettings, error) {
	set := &inabav1.DesktopSettings{}
	if db == nil {
		return set, nil
	}
	if err := db.AutoMigrate(&settingsRow{}); err != nil {
		return nil, err
	}
	var r settingsRow
	if err := db.Limit(1).Find(&r, "id = ?", "settings").Error; err != nil {
		return nil, err
	}
	return set, proto.Unmarshal(r.Data, set)
}

func (s *service) GetDesktopSettings(ctx context.Context, _ *inabav1.GetDesktopSettingsRequest) (*inabav1.DesktopSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.settings).(*inabav1.DesktopSettings), nil
}

func (s *service) SaveDesktopSettings(ctx context.Context, req *inabav1.DesktopSettings) (*inabav1.DesktopSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	set := proto.Clone(req).(*inabav1.DesktopSettings)
	data, err := proto.Marshal(set)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Held or let go before saving, so what is saved is what the machine does.
	if err := s.holdAwake(set.KeepAwake); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if s.db != nil {
		if err := s.db.Save(&settingsRow{ID: "settings", Data: data}).Error; err != nil {
			_ = s.holdAwake(s.settings.KeepAwake)
			return nil, connect.NewError(connect.CodeInternal, "could not save the desktop settings: "+err.Error())
		}
	}
	s.settings = set
	return proto.Clone(set).(*inabav1.DesktopSettings), nil
}
