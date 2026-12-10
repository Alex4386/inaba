package desktop

import (
	"context"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// settingsTable keeps the host's desktop settings.
const settingsTable = "desktop_settings"

// loadSettings is the saved settings; with none saved, agents do not get the desktop.
func loadSettings(db *gorm.DB) (*inabav1.DesktopSettings, error) {
	set := &inabav1.DesktopSettings{}
	if _, err := module.LoadSettings(db, settingsTable, set); err != nil {
		return nil, err
	}
	return set, nil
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
	s.mu.Lock()
	defer s.mu.Unlock()
	// Held or let go before saving, so what is saved is what the machine does.
	if err := s.holdAwake(set.KeepAwake); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := s.holdHeadless(set); err != nil {
		_ = s.holdAwake(s.settings.KeepAwake)
		_ = s.holdHeadless(s.settings)
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := module.SaveSettings(s.db, settingsTable, set); err != nil {
		_ = s.holdAwake(s.settings.KeepAwake)
		_ = s.holdHeadless(s.settings)
		return nil, connect.NewError(connect.CodeInternal, "could not save the desktop settings: "+err.Error())
	}
	s.settings = set
	return proto.Clone(set).(*inabav1.DesktopSettings), nil
}
