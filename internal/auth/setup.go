package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"dermaga/internal/store"
)

const (
	SettingTOTPPendingSecret = "admin_totp_pending_secret"
	SettingTOTPLastStep      = "admin_totp_last_step"
	SettingHookDomain        = "hook_domain"
	SettingGitHubAppID       = "github_app_id"
)

// SetupState represents the server-wide setup state machine (ARCHITECTURE §6.3).
type SetupState string

const (
	SetupStateUninitialized SetupState = "uninitialized"
	SetupStateAdminCreated  SetupState = "admin_created"
	SetupStateDomainSet     SetupState = "domain_set"
	SetupStateReady         SetupState = "ready"
)

// GetSetupState returns the current setup state derived from persisted settings.
func GetSetupState(ctx context.Context, s *store.Store) (SetupState, error) {
	_, err := s.GetSetting(ctx, SettingAdminPassword)
	if errors.Is(err, store.ErrNotFound) {
		return SetupStateUninitialized, nil
	}
	if err != nil {
		return "", fmt.Errorf("reading admin password setting: %w", err)
	}

	hookDomain, err := s.GetSetting(ctx, SettingHookDomain)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("reading hook domain setting: %w", err)
	}
	if hookDomain == "" {
		return SetupStateAdminCreated, nil
	}

	appID, err := s.GetSetting(ctx, SettingGitHubAppID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("reading GitHub App setting: %w", err)
	}
	if appID == "" {
		return SetupStateDomainSet, nil
	}

	return SetupStateReady, nil
}

// IsTOTPEnabled reports whether TOTP two-factor authentication is enabled for admin.
func IsTOTPEnabled(ctx context.Context, s *store.Store) bool {
	val, err := s.GetSetting(ctx, SettingTOTPEnabled)
	return err == nil && val == "true"
}

// LastTOTPStep returns the last accepted TOTP time step, or -1 if none.
func LastTOTPStep(ctx context.Context, s *store.Store) int64 {
	val, err := s.GetSetting(ctx, SettingTOTPLastStep)
	if err != nil || val == "" {
		return -1
	}
	step, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return -1
	}
	return step
}

// SaveLastTOTPStep persists the last accepted TOTP time step for replay prevention.
func SaveLastTOTPStep(ctx context.Context, s *store.Store, step int64) error {
	return s.SetSetting(ctx, SettingTOTPLastStep, strconv.FormatInt(step, 10))
}
