package bootstrap

import (
	"context"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	authStateCleanupInterval = 5 * time.Minute
	authStateCleanupTimeout  = 15 * time.Second
	authCodeReplayGrace      = time.Hour
)

type authStateCleanupTarget struct {
	name  string
	query string
	grace time.Duration
}

var authStateCleanupTargets = []authStateCleanupTarget{
	{
		name:  "auth_ephemeral_tokens",
		query: `DELETE FROM public.auth_ephemeral_tokens WHERE expires_at <= ?`,
	},
	{
		name:  "identity_saml_replay_keys",
		query: `DELETE FROM public.identity_saml_replay_keys WHERE expires_at <= ?`,
	},
	{
		name:  "identity_saml_pending_requests",
		query: `DELETE FROM public.identity_saml_pending_requests WHERE expires_at <= ?`,
	},
	{
		name:  "identity_proxy_tickets",
		query: `DELETE FROM public.identity_proxy_tickets WHERE expires_at <= ?`,
	},
	{
		name:  "identity_proxy_revoked_jtis",
		query: `DELETE FROM public.identity_proxy_revoked_jtis WHERE expires_at <= ?`,
	},
	{
		name:  "hosted_app_auth_tickets",
		query: `DELETE FROM public.hosted_app_auth_tickets WHERE expires_at <= ?`,
	},
	{
		name:  "identity_authorization_codes",
		query: `DELETE FROM public.identity_authorization_codes WHERE expires_at <= ?`,
		grace: authCodeReplayGrace,
	},
	{
		name:  "identity_oidc_consent_requests",
		query: `DELETE FROM public.identity_oidc_consent_requests WHERE expires_at <= ?`,
	},
}

func startAuthStateCleanup(ctx context.Context, db *gorm.DB, logger *zap.Logger) <-chan struct{} {
	done := make(chan struct{})
	if db == nil {
		close(done)
		return done
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(authStateCleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runCtx, cancel := context.WithTimeout(ctx, authStateCleanupTimeout)
				cleanupExpiredAuthState(runCtx, db, time.Now().UTC(), logger)
				cancel()
			}
		}
	}()
	return done
}

func cleanupExpiredAuthState(ctx context.Context, db *gorm.DB, now time.Time, logger *zap.Logger) {
	for _, target := range authStateCleanupTargets {
		if ctx.Err() != nil {
			return
		}
		cutoff := now.Add(-target.grace)
		if err := db.WithContext(ctx).Exec(target.query, cutoff).Error; err != nil && ctx.Err() == nil {
			logger.Warn(
				"expired auth state cleanup failed",
				zap.String("event", "auth.state.cleanup.failed"),
				zap.String("table", target.name),
				zap.Error(err),
			)
		}
	}
}
