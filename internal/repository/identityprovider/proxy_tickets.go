package identityprovider

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (r *Repository) CreateProxyTicket(ctx context.Context, ticket domainprovider.ProxyTicket) error {
	now := ticket.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_proxy_tickets (
			ticket_hash, provider_id, application_id, host, return_path,
			state_hash, user_id, source_session_id, expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		strings.TrimSpace(ticket.TicketHash),
		strings.TrimSpace(ticket.ProviderID),
		strings.TrimSpace(ticket.ApplicationID),
		strings.TrimSpace(ticket.Host),
		strings.TrimSpace(ticket.ReturnPath),
		strings.TrimSpace(ticket.StateHash),
		strings.TrimSpace(ticket.UserID),
		strings.TrimSpace(ticket.SourceSessionID),
		ticket.ExpiresAt.UTC(),
		now.UTC(),
	).Error
}

func (r *Repository) ConsumeProxyTicket(ctx context.Context, ticketHash string, now time.Time) (domainprovider.ProxyTicket, error) {
	now = now.UTC()
	var ticket domainprovider.ProxyTicket
	var consumedAt sql.NullTime
	err := r.db.WithContext(ctx).Raw(`
		UPDATE identity_proxy_tickets
		SET consumed_at = ?
		WHERE ticket_hash = ? AND consumed_at IS NULL AND expires_at > ?
		RETURNING ticket_hash, provider_id, application_id, host, return_path,
		          state_hash, user_id, source_session_id, expires_at, consumed_at, created_at
	`, now, strings.TrimSpace(ticketHash), now).Row().Scan(
		&ticket.TicketHash,
		&ticket.ProviderID,
		&ticket.ApplicationID,
		&ticket.Host,
		&ticket.ReturnPath,
		&ticket.StateHash,
		&ticket.UserID,
		&ticket.SourceSessionID,
		&ticket.ExpiresAt,
		&consumedAt,
		&ticket.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domainprovider.ProxyTicket{}, apperrors.ErrUnauthorized
	}
	if err != nil {
		return domainprovider.ProxyTicket{}, err
	}
	if consumedAt.Valid {
		ts := consumedAt.Time.UTC()
		ticket.ConsumedAt = &ts
	}
	return ticket, nil
}

func (r *Repository) RevokeProxySessionJTI(ctx context.Context, jti, providerID string, expiresAt, now time.Time) error {
	jti = strings.TrimSpace(jti)
	if jti == "" {
		return nil
	}
	return r.db.WithContext(ctx).Exec(`
		INSERT INTO identity_proxy_revoked_jtis (jti, provider_id, expires_at, revoked_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (jti) DO NOTHING
	`, jti, strings.TrimSpace(providerID), expiresAt.UTC(), now.UTC()).Error
}

func (r *Repository) IsProxySessionJTIRevoked(ctx context.Context, jti string, now time.Time) (bool, error) {
	jti = strings.TrimSpace(jti)
	if jti == "" {
		return false, nil
	}
	var found string
	err := r.db.WithContext(ctx).Raw(`
		SELECT jti
		FROM identity_proxy_revoked_jtis
		WHERE jti = ? AND expires_at > ?
		LIMIT 1
	`, jti, now.UTC()).Row().Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return found != "", nil
}
