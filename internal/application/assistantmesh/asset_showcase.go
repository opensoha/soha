package assistantmesh

import (
	"context"
	"strings"

	"github.com/google/uuid"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	publishedByAuthorPage     = 50
	publishedByAuthorMaxItems = 200
	publishedSummaryRunes     = 160
)

// PublishedAsset is the portal showcase projection of a published asset.
// Drafts, reviews, and unpublished edits are never included.
type PublishedAsset struct {
	ID      string
	Kind    string
	Title   string
	Summary string
}

// ListPublishedByAuthor returns only published, visible assets owned by the
// author. It deliberately does not use the review or global listing paths.
func (s *Service) ListPublishedByAuthor(ctx context.Context, principal domainidentity.Principal, authorUserID string) ([]PublishedAsset, error) {
	if _, err := s.prepare(ctx, principal); err != nil {
		return nil, err
	}
	authorUserID = strings.TrimSpace(authorUserID)
	if _, err := uuid.Parse(authorUserID); err != nil {
		return nil, apperrors.ErrNotFound
	}
	if s.store == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	if err := s.requireActive(ctx, authorUserID); err != nil {
		return []PublishedAsset{}, nil
	}
	result := make([]PublishedAsset, 0, 8)
	seen := make(map[string]struct{}, 8)
	for offset := 0; offset < publishedByAuthorMaxItems; offset += publishedByAuthorPage {
		records, err := s.store.List(ctx, "", authorUserID, publishedByAuthorPage, offset)
		if err != nil {
			return nil, err
		}
		for _, record := range records {
			if record.OwnerID != authorUserID || record.Kind == "mcp" || record.Kind == domain.KindWorkPulse {
				continue
			}
			value, err := decodePayload(record.Payload)
			if err != nil {
				return nil, err
			}
			if !sharedVisible(record, value, principal) {
				continue
			}
			if _, ok := seen[record.ID]; ok {
				continue
			}
			seen[record.ID] = struct{}{}
			title := strings.TrimSpace(value.Published.Input.Title)
			if title == "" {
				continue
			}
			result = append(result, PublishedAsset{
				ID: record.ID, Kind: record.Kind, Title: title,
				Summary: summarizePublished(value.Published.Input.Body),
			})
		}
		if len(records) < publishedByAuthorPage {
			break
		}
	}
	return result, nil
}

func summarizePublished(body string) string {
	text := strings.Join(strings.Fields(body), " ")
	runes := []rune(text)
	if len(runes) > publishedSummaryRunes {
		return string(runes[:publishedSummaryRunes])
	}
	return text
}
