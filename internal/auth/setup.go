package auth

import (
	"context"
	"strconv"

	"dermaga/internal/store"
)

const (
	SettingTOTPPendingSecret = "admin_totp_pending_secret"
	SettingTOTPLastStep      = "admin_totp_last_step"
	SettingHookDomain        = "hook_domain"
	SettingGitHubAppID       = "github_app_id"
)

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
