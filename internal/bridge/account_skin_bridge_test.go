package bridge

import (
	"testing"

	"vesper-launcher/internal/state"
)

func TestBridgeAccountModeAndValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	st := state.NewLauncherState()
	b := NewBridgeService(st)

	if err := b.HandleCommand("account.setMode", map[string]any{"mode": "register"}); err != nil {
		t.Fatalf("account.setMode failed: %v", err)
	}
	snap := st.GetSnapshot()
	if snap.Launcher.Account.Mode != "register" {
		t.Fatalf("expected account.mode='register', got %q", snap.Launcher.Account.Mode)
	}

	if err := b.HandleCommand("account.submit", map[string]any{
		"mode":     "login",
		"username": "TestNick",
		"password": "",
	}); err != nil {
		t.Fatalf("account.submit failed: %v", err)
	}
	snap = st.GetSnapshot()
	if snap.Launcher.Account.StatusError == "" {
		t.Fatalf("expected explicit statusError when password is missing in login mode")
	}
}

func TestBridgeSkinModelAndSettingsToggles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	st := state.NewLauncherState()
	b := NewBridgeService(st)

	_ = b.HandleCommand("skin.setModel", map[string]any{"modelId": "slim"})
	snap := st.GetSnapshot()
	if !snap.Launcher.Skin.SelectedSkinIsSlim || snap.Launcher.Skin.ModelPreferenceId != "slim" {
		t.Fatalf("expected slim model in snapshot, got %+v", snap.Launcher.Skin)
	}

	_ = b.HandleCommand("settings.setToggle", map[string]any{"field": "showSnapshotVersions", "value": true})
	_ = b.HandleCommand("settings.setToggle", map[string]any{"field": "autoMinimizeOnLaunch", "value": false})
	snap = st.GetSnapshot()
	if !snap.Launcher.Settings.ShowSnapshotVersions || snap.Launcher.Settings.AutoMinimizeOnLaunch {
		t.Fatalf("settings toggles not reflected in snapshot: %+v", snap.Launcher.Settings)
	}
}
