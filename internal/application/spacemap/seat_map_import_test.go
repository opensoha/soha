package spacemap

import (
	"context"
	"errors"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubSeatMapConverter struct {
	response SeatMapAIResponse
	err      error
	lastReq  SeatMapAIRequest
}

func (s *stubSeatMapConverter) ConvertSeatMap(_ context.Context, _ domainidentity.Principal, req SeatMapAIRequest) (SeatMapAIResponse, error) {
	s.lastReq = req
	if s.err != nil {
		return SeatMapAIResponse{}, s.err
	}
	return s.response, nil
}

const sampleSeatMapPNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestImportSeatMapConvertsAndMatchesActivePeople(t *testing.T) {
	repo := newFakeRepo()
	repo.people["u-ada"] = Person{UserID: "u-ada", DisplayName: "Ada Lin"}
	repo.people["u-bob"] = Person{UserID: "u-bob", DisplayName: "Bob Chen"}

	svc := newServiceForTest(
		repo,
		[]string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage, appaccess.PermObserveAIChatUse},
		nil, nil, nil, nil,
	)
	converter := &stubSeatMapConverter{
		response: SeatMapAIResponse{
			Model:     "gpt-4o",
			RequestID: "req-seat-1",
			Content: "```json\n" + `{
				"name": "3F R&D",
				"width": 18,
				"depth": 12,
				"seats": [
					{"label": "A-01", "x": 2.34, "y": 3.16, "personName": "Ada Lin"},
					{"label": "A-02", "x": 99.0, "y": -2.0, "personName": "Unknown Person"},
					{"label": "", "x": 5.0, "y": 4.0}
				],
				"warnings": ["Right corner slightly cropped"]
			}` + "\n```",
		},
	}
	svc.SetSeatMapAIConverter(converter)

	result, err := svc.ImportSeatMap(context.Background(), testPrincipal("admin-1"), testAccess(), SeatMapImportInput{
		ImageDataURL: sampleSeatMapPNG,
		FloorName:    "HQ 3F",
		WidthHint:    18,
		DepthHint:    12,
		Notes:        "Two rows facing north",
	})
	if err != nil {
		t.Fatalf("ImportSeatMap failed: %v", err)
	}
	if result.Name != "HQ 3F" {
		t.Fatalf("expected floor name override HQ 3F, got %q", result.Name)
	}
	if result.Width != 18 || result.Depth != 12 {
		t.Fatalf("unexpected dimensions: %.1f x %.1f", result.Width, result.Depth)
	}
	if result.Model != "gpt-4o" || result.RequestID != "req-seat-1" {
		t.Fatalf("unexpected metadata: model=%q requestID=%q", result.Model, result.RequestID)
	}
	if len(result.Placements) != 3 {
		t.Fatalf("expected 3 placements, got %d", len(result.Placements))
	}
	if result.Placements[0].UserID != "u-ada" || result.Placements[0].X != 2.3 || result.Placements[0].Y != 3.2 {
		t.Fatalf("unexpected first placement: %+v", result.Placements[0])
	}
	if result.Placements[1].UserID != "" || result.Placements[1].X != 17.5 || result.Placements[1].Y != 0.5 {
		t.Fatalf("expected clamped coordinates and empty user for unmatched person, got %+v", result.Placements[1])
	}
	if result.Placements[2].Label != "Seat 03" {
		t.Fatalf("expected fallback seat label Seat 03, got %q", result.Placements[2].Label)
	}
	if len(result.Warnings) < 2 {
		t.Fatalf("expected AI warning + unmatched person warning, got %v", result.Warnings)
	}
	if converter.lastReq.ImageDataURL != sampleSeatMapPNG {
		t.Fatalf("expected image data URL forwarded to converter")
	}
}

func TestImportSeatMapRequiresPermissionsAndValidImage(t *testing.T) {
	repo := newFakeRepo()
	// Missing observe.ai.chat
	svcNoAI := newServiceForTest(
		repo,
		[]string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage},
		nil, nil, nil, nil,
	)
	svcNoAI.SetSeatMapAIConverter(&stubSeatMapConverter{})
	if _, err := svcNoAI.ImportSeatMap(context.Background(), testPrincipal("u-1"), testAccess(), SeatMapImportInput{ImageDataURL: sampleSeatMapPNG}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied without observe.ai.chat, got %v", err)
	}

	// Invalid image scheme
	svc := newServiceForTest(
		repo,
		[]string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage, appaccess.PermObserveAIChatUse},
		nil, nil, nil, nil,
	)
	svc.SetSeatMapAIConverter(&stubSeatMapConverter{})
	if _, err := svc.ImportSeatMap(context.Background(), testPrincipal("u-1"), testAccess(), SeatMapImportInput{ImageDataURL: "https://example.com/map.png"}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for non-data URL, got %v", err)
	}

	// Missing converter returns ErrServiceUnavailable
	svcNoConverter := newServiceForTest(
		repo,
		[]string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage, appaccess.PermObserveAIChatUse},
		nil, nil, nil, nil,
	)
	if _, err := svcNoConverter.ImportSeatMap(context.Background(), testPrincipal("u-1"), testAccess(), SeatMapImportInput{ImageDataURL: sampleSeatMapPNG}); !errors.Is(err, apperrors.ErrServiceUnavailable) {
		t.Fatalf("expected ErrServiceUnavailable without AI converter, got %v", err)
	}
}
