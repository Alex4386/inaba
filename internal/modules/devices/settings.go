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
	"github.com/Alex4386/inaba/pkg/module"
)

// settingsTable keeps the host's device settings.
const settingsTable = "devices_settings"

func loadSettings(db *gorm.DB) (*inabav1.DevicesSettings, error) {
	set := &inabav1.DevicesSettings{}
	saved, err := module.LoadSettings(db, settingsTable, set)
	if err != nil {
		return nil, err
	}
	// Agents may use devices until someone says otherwise; saved settings decide, even
	// empty ones, which is what agent access off marshals to.
	if !saved {
		set.AgentAccess = true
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := module.SaveSettings(s.db, settingsTable, set); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not save the device settings: "+err.Error())
	}
	if s.settings.AgentAccess && !set.AgentAccess {
		s.stopping.Add(1)
		go func() {
			defer s.stopping.Done()
			s.stopDaemon()
		}()
	}
	s.settings = set
	s.rescan()
	return proto.Clone(set).(*inabav1.DevicesSettings), nil
}
