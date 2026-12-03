package spacemap

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	visitCursorVersion = "v1."
	visitMaxCursorSize = 1500
)

type visitCursor struct {
	Fingerprint string                   `json:"query"`
	From        time.Time                `json:"from"`
	Until       time.Time                `json:"until"`
	After       domainmesh.VisitPosition `json:"after"`
}

func visitFingerprint(actor uuid.UUID, scope string, query domainmesh.VisitQuery) string {
	key := strings.Join([]string{
		actor.String(), scope, query.VisitorID.String(), query.RecipientID.String(),
		query.From.Format(time.RFC3339Nano), query.Until.Format(time.RFC3339Nano), query.VisitorQuery,
	}, "\x00")
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func encodeVisitCursor(cursor visitCursor) (string, error) {
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", fmt.Errorf("encode assistant visit cursor: %w", err)
	}
	return visitCursorVersion + base64.RawURLEncoding.EncodeToString(payload), nil
}

// A cursor only positions a query. Scope and permission are checked on every
// page before decoding; the fingerprint detects reuse with different filters.
func decodeVisitCursor(raw string) (visitCursor, error) {
	var cursor visitCursor
	if raw == "" {
		return cursor, nil
	}
	value, ok := strings.CutPrefix(raw, visitCursorVersion)
	if !ok || len(raw) > visitMaxCursorSize {
		return cursor, invalidVisitCursor()
	}
	payload, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(payload, &cursor) != nil {
		return cursor, invalidVisitCursor()
	}
	if cursor.After.ID == uuid.Nil || cursor.After.Kind != domainmesh.VisitInquiry && cursor.After.Kind != domainmesh.VisitDelegation {
		return cursor, invalidVisitCursor()
	}
	return cursor, nil
}

func invalidVisitCursor() error {
	return fmt.Errorf("%w: invalid assistant visit cursor for this query", apperrors.ErrInvalidArgument)
}
