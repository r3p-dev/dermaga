package auth_test

import (
	"context"
	"path/filepath"
	"testing"

	"dermaga/internal/auth"
	"dermaga/internal/store"
)

func TestSetupStateMachine_SETUP1(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "setup-state.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	state, err := auth.GetSetupState(ctx, s)
	if err != nil || state != auth.SetupStateUninitialized {
		t.Fatalf("expected uninitialized, got %q (err=%v)", state, err)
	}

	if err := auth.SetAdminPassword(ctx, s, "panel", "correct-horse-battery"); err != nil {
		t.Fatalf("SetAdminPassword failed: %v", err)
	}
	state, err = auth.GetSetupState(ctx, s)
	if err != nil || state != auth.SetupStateAdminCreated {
		t.Fatalf("expected admin_created, got %q (err=%v)", state, err)
	}

	if err := s.SetSetting(ctx, auth.SettingHookDomain, "hooks.example.com"); err != nil {
		t.Fatalf("SetSetting hook_domain failed: %v", err)
	}
	state, err = auth.GetSetupState(ctx, s)
	if err != nil || state != auth.SetupStateDomainSet {
		t.Fatalf("expected domain_set, got %q (err=%v)", state, err)
	}

	if err := s.SetSetting(ctx, auth.SettingGitHubAppID, "12345"); err != nil {
		t.Fatalf("SetSetting github_app_id failed: %v", err)
	}
	state, err = auth.GetSetupState(ctx, s)
	if err != nil || state != auth.SetupStateReady {
		t.Fatalf("expected ready, got %q (err=%v)", state, err)
	}
}
