package desktop

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktophelper"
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
	return s.withHelper(), nil
}

// withHelper is the settings with the Windows helper as it is now, which is never saved.
func (s *service) withHelper() *inabav1.DesktopSettings {
	// Asked of Windows before the lock: the first time a build's version is read, its program is run.
	h := s.helperStatus()
	s.mu.Lock()
	defer s.mu.Unlock()
	set := proto.Clone(s.settings).(*inabav1.DesktopSettings)
	h.Asking = s.helperAsking
	set.Helper = h
	set.DesktopHelper = h.State == inabav1.DesktopHelperState_DESKTOP_HELPER_STATE_STOPPED || h.State == inabav1.DesktopHelperState_DESKTOP_HELPER_STATE_RUNNING
	return set
}

// helperStatus is the Windows helper as desktophelper.Query finds it, without the question open.
func (s *service) helperStatus() *inabav1.DesktopHelper {
	st := desktophelper.Query()
	// desktophelper's states are DesktopHelperState's.
	return &inabav1.DesktopHelper{State: inabav1.DesktopHelperState(st.State), Version: st.Version, Update: st.Update()}
}

func (s *service) RequestDesktopHelper(ctx context.Context, req *inabav1.RequestDesktopHelperRequest) (*inabav1.DesktopHelper, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	if err := s.askHelper(desktophelper.Action(req.GetAction())); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return s.withHelper().GetHelper(), nil
}

// askHelper puts the question of a up at the machine, when it fits the helper as it is, and gives back at once: the
// person there answers when they do.
func (s *service) askHelper(a desktophelper.Action) error {
	st := desktophelper.Query()
	if !desktophelper.Offers(st, a) {
		if st.State == desktophelper.Unknown {
			return errors.New("the desktop helper is for Windows hosts")
		}
		return errors.New("that does not fit the desktop helper as it is now: read the settings again")
	}
	if !desktophelper.CanAsk() {
		return desktophelper.ErrNoOneToAsk
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.helperAsking != 0 {
		return errors.New("a question about the desktop helper is already open at the machine")
	}
	// Asked only once the question is up at the machine, so a request that could not be put says so.
	if err := desktophelper.Ask(a, func(err error) {
		if err != nil {
			slog.Info("the desktop helper was not changed", "action", a, "err", err)
		}
		s.mu.Lock()
		s.helperAsking = 0
		s.mu.Unlock()
	}); err != nil {
		return err
	}
	s.helperAsking = inabav1.DesktopHelperAction(a)
	return nil
}

func (s *service) SaveDesktopSettings(ctx context.Context, req *inabav1.DesktopSettings) (*inabav1.DesktopSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	set := proto.Clone(req).(*inabav1.DesktopSettings)
	// What the host finds of the helper is not saved (DesktopSettings.desktop_helper); a client from before
	// RequestDesktopHelper asks for it to be installed by turning it on.
	install := set.DesktopHelper
	set.DesktopHelper, set.Helper = false, nil
	if err := s.saveSettings(set); err != nil {
		return nil, err
	}
	if install && desktophelper.Offers(desktophelper.Query(), desktophelper.Install) {
		if err := s.askHelper(desktophelper.Install); err != nil {
			slog.Info("could not ask at the machine to install the desktop helper", "err", err)
		}
	}
	return s.withHelper(), nil
}

// saveSettings holds what set asks of the machine, then saves it.
func (s *service) saveSettings(set *inabav1.DesktopSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Held or let go before saving, so what is saved is what the machine does.
	if err := s.holdAwake(set.KeepAwake); err != nil {
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := s.holdHeadless(set); err != nil {
		_ = s.holdAwake(s.settings.KeepAwake)
		_ = s.holdHeadless(s.settings)
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := module.SaveSettings(s.db, settingsTable, set); err != nil {
		_ = s.holdAwake(s.settings.KeepAwake)
		_ = s.holdHeadless(s.settings)
		return connect.NewError(connect.CodeInternal, "could not save the desktop settings: "+err.Error())
	}
	s.holdHelper(s.helperFor(set))
	s.settings = set
	return nil
}
