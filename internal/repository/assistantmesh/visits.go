package assistantmesh

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
)

// ListVisitMetadata reads both projections in one PostgreSQL snapshot. The
// full scoped window contributes to counts, while every returned array is bounded.
func (r *Repository) ListVisitMetadata(ctx context.Context, query domain.VisitQuery) (domain.VisitProjection, error) {
	if query.Limit < 1 || query.Limit > 100 || query.From.IsZero() || !query.From.Before(query.Until) || query.Until.Sub(query.From) > 30*24*time.Hour {
		return domain.VisitProjection{}, fmt.Errorf("%w: invalid assistant visit bounds", apperrors.ErrInvalidArgument)
	}
	statement, args := visitMetadataSQL(query)
	var data []byte
	if err := dbtx.DB(ctx, r.db).Raw(statement, args...).Row().Scan(&data); err != nil {
		return domain.VisitProjection{}, fmt.Errorf("list assistant visit metadata: %w", err)
	}
	var result domain.VisitProjection
	if err := json.Unmarshal(data, &result); err != nil {
		return domain.VisitProjection{}, fmt.Errorf("decode assistant visit metadata: %w", err)
	}
	return result, nil
}

func visitMetadataSQL(query domain.VisitQuery) (string, []any) {
	var eligibleVisitorWhere, positionWhere, matchingVisitorQuery string
	var args []any
	if query.VisitorID != uuid.Nil {
		eligibleVisitorWhere += " AND id = ?"
		args = append(args, query.VisitorID)
	}
	if query.VisitorQuery != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query.VisitorQuery) + "%"
		eligibleVisitorWhere += ` AND (display_name ILIKE ? ESCAPE '\' OR username ILIKE ? ESCAPE '\')`
		args = append(args, pattern, pattern)
		matchingVisitorQuery = " UNION (SELECT id FROM eligible_visitors ORDER BY id LIMIT 100)"
	}
	sourceWhere := `caller_id <> owner_id AND created_at >= ? AND created_at < ?`
	sourceArgs := []any{ceilVisitTimestamp(query.From), ceilVisitTimestamp(query.Until)}
	if query.VisitorID != uuid.Nil {
		sourceWhere += " AND caller_id = ?"
		sourceArgs = append(sourceArgs, query.VisitorID)
	}
	if query.RecipientID != uuid.Nil {
		sourceWhere += " AND owner_id = ?"
		sourceArgs = append(sourceArgs, query.RecipientID)
	}
	args = append(args, sourceArgs...)
	args = append(args, sourceArgs...)
	args = append(args, domain.VisitDirectionLimit+1, domain.VisitDirectionLimit)
	if query.After != nil {
		positionWhere = " WHERE (created_at, kind, id) < (?, ?, ?::uuid)"
		args = append(args, query.After.VisitedAt, string(query.After.Kind), query.After.ID)
	}
	args = append(args, query.Limit+1, query.Limit, domain.VisitDirectionLimit, query.Limit)

	return `WITH eligible_visitors AS NOT MATERIALIZED (
		SELECT id FROM users WHERE status = 'active'` + eligibleVisitorWhere + `
	), source_rows AS (
		SELECT id, caller_id, owner_id, created_at, 'inquiry'::text COLLATE "C" AS kind
		FROM assistant_mesh_inquiries WHERE ` + sourceWhere + `
		UNION ALL
		SELECT id, caller_id, owner_id, created_at, 'delegation'::text COLLATE "C" AS kind
		FROM assistant_mesh_delegations WHERE ` + sourceWhere + `
	), visits AS MATERIALIZED (
		SELECT source_rows.* FROM source_rows
		JOIN eligible_visitors visitor ON visitor.id = source_rows.caller_id
		JOIN users recipient ON recipient.id = source_rows.owner_id AND recipient.status = 'active'
	), ranked AS (
		SELECT caller_id, owner_id, COUNT(*) AS count FROM visits
		GROUP BY caller_id, owner_id ORDER BY count DESC, caller_id, owner_id LIMIT ?
	), directions AS (
		SELECT caller_id, owner_id, count FROM ranked ORDER BY count DESC, caller_id, owner_id LIMIT ?
	), candidates AS (
		SELECT id, caller_id, owner_id, created_at, kind FROM visits` + positionWhere + `
		ORDER BY created_at DESC, kind DESC, id DESC LIMIT ?
	), timeline AS (
		SELECT id, caller_id, owner_id, created_at, kind FROM candidates
		ORDER BY created_at DESC, kind DESC, id DESC LIMIT ?
	), people AS (
		SELECT caller_id AS id FROM directions UNION SELECT owner_id FROM directions
		UNION SELECT caller_id FROM timeline UNION SELECT owner_id FROM timeline` + matchingVisitorQuery + `
	)
	SELECT jsonb_build_object(
		'people', COALESCE((SELECT jsonb_agg(jsonb_build_object('userId', u.id, 'displayName',
			LEFT(COALESCE(NULLIF(btrim(u.display_name), ''), NULLIF(btrim(u.username), ''), u.id::text), 256)) ORDER BY u.id)
			FROM people p JOIN users u ON u.id = p.id), '[]'::jsonb),
		'directions', COALESCE((SELECT jsonb_agg(jsonb_build_object('visitorUserId', caller_id, 'recipientUserId', owner_id, 'count', count)
			ORDER BY count DESC, caller_id, owner_id) FROM directions), '[]'::jsonb),
		'records', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'kind', kind, 'visitorUserId', caller_id, 'recipientUserId', owner_id, 'visitedAt', created_at)
			ORDER BY created_at DESC, kind DESC, id DESC) FROM timeline), '[]'::jsonb),
		'graphTruncated', (SELECT count(*) > ? FROM ranked),
		'hasMore', (SELECT count(*) > ? FROM candidates)
	)`, args
}

// PostgreSQL stores microseconds. Rounding either bound upward preserves
// the exact [from, until) comparison against those stored timestamps.
func ceilVisitTimestamp(value time.Time) time.Time {
	return value.Add(time.Microsecond - time.Nanosecond).Truncate(time.Microsecond)
}
