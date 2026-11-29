package devices

import (
	"context"
	"path/filepath"
	"strings"
	"unicode"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// settingsRow keeps the host's device settings, one row.
type settingsRow struct {
	ID   string `gorm:"primaryKey"`
	Data []byte
}

func (settingsRow) TableName() string { return "devices_settings" }

func loadSettings(db *gorm.DB) (*inabav1.DevicesSettings, error) {
	// Agents may use devices until someone says otherwise.
	set := &inabav1.DevicesSettings{AgentAccess: true}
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
	// A saved row decides, even an empty one: settings with agent access off marshal to no bytes.
	if r.ID != "" {
		set = &inabav1.DevicesSettings{}
		if err := proto.Unmarshal(r.Data, set); err != nil {
			return nil, err
		}
	}
	return set, nil
}

func (s *service) GetDevicesSettings(ctx context.Context, _ *inabav1.GetDevicesSettingsRequest) (*inabav1.DevicesSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.settings).(*inabav1.DevicesSettings), nil
}

func (s *service) SaveDevicesSettings(ctx context.Context, req *inabav1.DevicesSettings) (*inabav1.DevicesSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	set := proto.Clone(req).(*inabav1.DevicesSettings)
	set.AndroidSdkPath = strings.TrimSpace(set.AndroidSdkPath)
	if p := set.AndroidSdkPath; p != "" && (!filepath.IsAbs(p) || len(p) > 4096 || strings.ContainsFunc(p, unicode.IsControl)) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the Android SDK's folder is an absolute path")
	}
	data, err := proto.Marshal(set)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		if err := s.db.Save(&settingsRow{ID: "settings", Data: data}).Error; err != nil {
			return nil, connect.NewError(connect.CodeInternal, "could not save the device settings: "+err.Error())
		}
	}
	if s.settings.AgentAccess && !set.AgentAccess {
		s.stopping.Add(1)
		go func() {
			defer s.stopping.Done()
			s.stopDaemon()
		}()
	}
	s.settings = set
	return proto.Clone(set).(*inabav1.DevicesSettings), nil
}
