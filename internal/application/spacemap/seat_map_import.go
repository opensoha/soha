package spacemap

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	maxSeatMapImageDataURLBytes = 8 << 20
	maxSeatMapNotesRunes        = 1000
	defaultImportedFloorWidth   = 20.0
	defaultImportedFloorDepth   = 14.0
	maxImportedFloorDimension   = 500.0
	maxImportedPeopleLookups    = 60
)

var seatMapImageDataURLPattern = regexp.MustCompile(`^data:image/(png|jpeg|jpg|webp);base64,[A-Za-z0-9+/=\r\n]+$`)

// SeatMapAIRequest is the bounded multimodal prompt sent to the configured AI Workbench model.
type SeatMapAIRequest struct {
	SystemPrompt string
	UserPrompt   string
	ImageDataURL string
}

// SeatMapAIResponse is the normalized response from the AI Workbench relay.
type SeatMapAIResponse struct {
	Content   string
	Model     string
	RequestID string
}

// SeatMapAIConverter bridges space-map seat conversion onto the AI Workbench model relay.
type SeatMapAIConverter interface {
	ConvertSeatMap(ctx context.Context, principal domainidentity.Principal, req SeatMapAIRequest) (SeatMapAIResponse, error)
}

// SeatMapImportInput holds an uploaded enterprise seating chart image and optional calibration hints.
type SeatMapImportInput struct {
	ImageDataURL string
	FloorName    string
	WidthHint    float64
	DepthHint    float64
	Notes        string
}

// SeatMapImportResult is a previewable 3D office floor draft produced by the AI Workbench model.
type SeatMapImportResult struct {
	Name       string
	Width      float64
	Depth      float64
	Placements []Placement
	Warnings   []string
	Model      string
	RequestID  string
}

// SetSeatMapAIConverter attaches the AI Workbench multimodal converter used by office seat-map import.
func (s *Service) SetSeatMapAIConverter(converter SeatMapAIConverter) {
	if s == nil {
		return
	}
	s.seatMapAI = converter
}

// ImportSeatMap sends an enterprise office seating map image to the AI Workbench model
// and returns a validated, previewable 3D floor draft without persisting it.
func (s *Service) ImportSeatMap(
	ctx context.Context,
	principal domainidentity.Principal,
	access domainidentity.AccessContext,
	input SeatMapImportInput,
) (SeatMapImportResult, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return SeatMapImportResult{}, err
	}
	canManage, _ := s.capabilities(ctx, principal)
	if !canManage {
		return SeatMapImportResult{}, apperrors.ErrAccessDenied
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse); err != nil {
		return SeatMapImportResult{}, err
	}
	if err := validateSeatMapImportInput(input); err != nil {
		return SeatMapImportResult{}, err
	}
	if s.seatMapAI == nil {
		return SeatMapImportResult{}, fmt.Errorf("%w: AI Workbench model converter is not configured", apperrors.ErrServiceUnavailable)
	}

	response, err := s.seatMapAI.ConvertSeatMap(ctx, principal, SeatMapAIRequest{
		SystemPrompt: seatMapImportSystemPrompt(),
		UserPrompt:   seatMapImportUserPrompt(input),
		ImageDataURL: strings.TrimSpace(input.ImageDataURL),
	})
	if err != nil {
		return SeatMapImportResult{}, err
	}

	result, err := s.parseSeatMapAIOutput(ctx, input, response)
	if err != nil {
		return SeatMapImportResult{}, err
	}
	return result, nil
}

func validateSeatMapImportInput(input SeatMapImportInput) error {
	image := strings.TrimSpace(input.ImageDataURL)
	if image == "" {
		return fmt.Errorf("%w: imageDataUrl is required", apperrors.ErrInvalidArgument)
	}
	if len(image) > maxSeatMapImageDataURLBytes {
		return fmt.Errorf("%w: imageDataUrl exceeds size limit", apperrors.ErrInvalidArgument)
	}
	if !seatMapImageDataURLPattern.MatchString(image) {
		return fmt.Errorf("%w: imageDataUrl must be a base64 PNG, JPEG, or WebP data URL", apperrors.ErrInvalidArgument)
	}
	if utf8.RuneCountInString(strings.TrimSpace(input.FloorName)) > maxFloorNameRunes {
		return fmt.Errorf("%w: floorName exceeds %d characters", apperrors.ErrInvalidArgument, maxFloorNameRunes)
	}
	if utf8.RuneCountInString(strings.TrimSpace(input.Notes)) > maxSeatMapNotesRunes {
		return fmt.Errorf("%w: notes exceeds %d characters", apperrors.ErrInvalidArgument, maxSeatMapNotesRunes)
	}
	if input.WidthHint != 0 && (math.IsNaN(input.WidthHint) || math.IsInf(input.WidthHint, 0) || input.WidthHint < 1 || input.WidthHint > maxImportedFloorDimension) {
		return fmt.Errorf("%w: widthHint must be between 1 and %.0f meters", apperrors.ErrInvalidArgument, maxImportedFloorDimension)
	}
	if input.DepthHint != 0 && (math.IsNaN(input.DepthHint) || math.IsInf(input.DepthHint, 0) || input.DepthHint < 1 || input.DepthHint > maxImportedFloorDimension) {
		return fmt.Errorf("%w: depthHint must be between 1 and %.0f meters", apperrors.ErrInvalidArgument, maxImportedFloorDimension)
	}
	return nil
}

func seatMapImportSystemPrompt() string {
	return strings.Join([]string{
		"You are a spatial layout analyst converting an enterprise office seating map image into a clean 3D floor draft.",
		"Return STRICT JSON ONLY with no markdown prose outside the JSON object.",
		"Schema:",
		`{"name":"string","width":20,"depth":14,"seats":[{"label":"A-01","x":2.5,"y":3.0,"personName":"optional"}],"warnings":["optional string"]}`,
		"Rules:",
		"1. Coordinate origin (0,0) is top-left of the floor plan; x increases rightward (meters, 0..width), y increases downward (meters, 0..depth).",
		"2. Keep desks neatly aligned in rows/clusters matching the image, leaving ~1.4m between desk centers and >=1.5m for main aisles.",
		"3. Extract every legible seat code or desk label; if unlabeled, generate consistent labels such as A-01, A-02, B-01.",
		"4. Only include personName when a person's name is visibly written on that seat in the image.",
		"5. Cap at 500 seats. Add a concise note in warnings if any region of the image was blurry or partially cropped.",
	}, "\n")
}

func seatMapImportUserPrompt(input SeatMapImportInput) string {
	parts := []string{"Analyze the attached enterprise seating map image and convert it into the JSON 3D seat layout draft."}
	if name := strings.TrimSpace(input.FloorName); name != "" {
		parts = append(parts, fmt.Sprintf("Floor name hint: %s", name))
	}
	if input.WidthHint > 0 && input.DepthHint > 0 {
		parts = append(parts, fmt.Sprintf("Target floor dimensions: %.1f m wide by %.1f m deep.", input.WidthHint, input.DepthHint))
	} else if input.WidthHint > 0 {
		parts = append(parts, fmt.Sprintf("Target floor width: %.1f m.", input.WidthHint))
	} else if input.DepthHint > 0 {
		parts = append(parts, fmt.Sprintf("Target floor depth: %.1f m.", input.DepthHint))
	}
	if notes := strings.TrimSpace(input.Notes); notes != "" {
		parts = append(parts, fmt.Sprintf("Additional layout notes: %s", notes))
	}
	return strings.Join(parts, "\n")
}

type aiSeatDraftPayload struct {
	Name     string `json:"name"`
	Width    float64 `json:"width"`
	Depth    float64 `json:"depth"`
	Seats    []struct {
		Label      string  `json:"label"`
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		PersonName string  `json:"personName"`
	} `json:"seats"`
	Placements []struct {
		Label      string  `json:"label"`
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		PersonName string  `json:"personName"`
	} `json:"placements"`
	Warnings []string `json:"warnings"`
}

func (s *Service) parseSeatMapAIOutput(
	ctx context.Context,
	input SeatMapImportInput,
	response SeatMapAIResponse,
) (SeatMapImportResult, error) {
	jsonText, ok := extractJSONObject(response.Content)
	if !ok {
		return SeatMapImportResult{}, fmt.Errorf("%w: AI model did not return a valid JSON seat layout", apperrors.ErrInvalidArgument)
	}
	var payload aiSeatDraftPayload
	if err := json.Unmarshal([]byte(jsonText), &payload); err != nil {
		return SeatMapImportResult{}, fmt.Errorf("%w: could not parse AI seat layout JSON", apperrors.ErrInvalidArgument)
	}

	name := normalizeImportedFloorName(input.FloorName, payload.Name)
	width := clampImportedDimension(payload.Width, input.WidthHint, defaultImportedFloorWidth)
	depth := clampImportedDimension(payload.Depth, input.DepthHint, defaultImportedFloorDepth)

	rawSeats := payload.Seats
	if len(rawSeats) == 0 && len(payload.Placements) > 0 {
		rawSeats = payload.Placements
	}

	warnings := normalizeImportWarnings(payload.Warnings)
	if len(rawSeats) > MaxPlacements {
		rawSeats = rawSeats[:MaxPlacements]
		warnings = append(warnings, fmt.Sprintf("Truncated extracted seats to the %d placement limit.", MaxPlacements))
	}

	placements, unmatchedPeople := s.buildImportedPlacements(ctx, rawSeats, width, depth)
	if unmatchedPeople > 0 {
		warnings = append(warnings, fmt.Sprintf("%d detected occupant name(s) did not uniquely match an active employee and were left unassigned.", unmatchedPeople))
	}
	if len(placements) == 0 {
		warnings = append(warnings, "No seats were detected in the uploaded image. Try a clearer image or add seats manually.")
	}

	return SeatMapImportResult{
		Name:       name,
		Width:      width,
		Depth:      depth,
		Placements: placements,
		Warnings:   warnings,
		Model:      strings.TrimSpace(response.Model),
		RequestID:  strings.TrimSpace(response.RequestID),
	}, nil
}

func normalizeImportedFloorName(inputName, payloadName string) string {
	name := strings.TrimSpace(inputName)
	if name == "" {
		name = strings.TrimSpace(payloadName)
	}
	if name == "" {
		name = "Imported Office Floor"
	}
	if utf8.RuneCountInString(name) > maxFloorNameRunes {
		return string([]rune(name)[:maxFloorNameRunes])
	}
	return name
}

func normalizeImportWarnings(rawWarnings []string) []string {
	warnings := make([]string, 0, len(rawWarnings)+2)
	for _, w := range rawWarnings {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if utf8.RuneCountInString(w) > 500 {
			w = string([]rune(w)[:500])
		}
		warnings = append(warnings, w)
	}
	return warnings
}

func (s *Service) buildImportedPlacements(
	ctx context.Context,
	rawSeats []struct {
		Label      string  `json:"label"`
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		PersonName string  `json:"personName"`
	},
	width, depth float64,
) ([]Placement, int) {
	placements := make([]Placement, 0, len(rawSeats))
	assignedUsers := make(map[string]struct{})
	lookupCount := 0
	unmatchedPeople := 0

	for idx, raw := range rawSeats {
		label := strings.TrimSpace(raw.Label)
		if label == "" {
			label = fmt.Sprintf("Seat %02d", idx+1)
		}
		if utf8.RuneCountInString(label) > maxLabelRunes {
			label = string([]rune(label)[:maxLabelRunes])
		}
		placement := Placement{
			ID:    fmt.Sprintf("seat-ai-%03d", idx+1),
			Label: label,
			Kind:  PlacementKindSeat,
			X:     roundTenth(clampCoordinate(raw.X, width)),
			Y:     roundTenth(clampCoordinate(raw.Y, depth)),
		}
		if personName := strings.TrimSpace(raw.PersonName); personName != "" && s.repo != nil && lookupCount < maxImportedPeopleLookups {
			lookupCount++
			if matchedUserID, matched := s.matchActivePerson(ctx, personName, assignedUsers); matched {
				placement.UserID = matchedUserID
				assignedUsers[matchedUserID] = struct{}{}
			} else {
				unmatchedPeople++
			}
		}
		placements = append(placements, placement)
	}
	return placements, unmatchedPeople
}

func (s *Service) matchActivePerson(ctx context.Context, personName string, assigned map[string]struct{}) (string, bool) {
	candidates, err := s.repo.SearchPeople(ctx, personName, 5)
	if err != nil || len(candidates) == 0 {
		return "", false
	}
	var exactMatches []string
	for _, candidate := range candidates {
		if strings.EqualFold(strings.TrimSpace(candidate.DisplayName), personName) {
			exactMatches = append(exactMatches, candidate.UserID)
		}
	}
	if len(exactMatches) != 1 {
		return "", false
	}
	if _, alreadyUsed := assigned[exactMatches[0]]; alreadyUsed {
		return "", false
	}
	return exactMatches[0], true
}

func extractJSONObject(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return "", false
	}
	return trimmed[start : end+1], true
}

func clampImportedDimension(aiValue, hint, fallback float64) float64 {
	chosen := aiValue
	if math.IsNaN(chosen) || math.IsInf(chosen, 0) || chosen < 2 || chosen > maxImportedFloorDimension {
		chosen = hint
	}
	if math.IsNaN(chosen) || math.IsInf(chosen, 0) || chosen < 2 || chosen > maxImportedFloorDimension {
		chosen = fallback
	}
	return roundTenth(chosen)
}

func clampCoordinate(value, limit float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 1
	}
	margin := 0.5
	if limit <= 1.2 {
		margin = 0
	}
	if value < margin {
		return margin
	}
	if value > limit-margin {
		return limit - margin
	}
	return value
}

func roundTenth(value float64) float64 {
	return math.Round(value*10) / 10
}
