package spacemap

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	// FloorKindOffice is a general office floor.
	FloorKindOffice FloorKind = "office"
	// FloorKindMachineRoom is a restricted infrastructure room.
	FloorKindMachineRoom FloorKind = "machine_room"

	// PlacementKindSeat is an assignable person seat.
	PlacementKindSeat PlacementKind = "seat"
	// PlacementKindRack is a measurable equipment rack.
	PlacementKindRack PlacementKind = "rack"
	// PlacementKindServer is a server asset.
	PlacementKindServer PlacementKind = "server"
	// PlacementKindSwitch is a network switch asset.
	PlacementKindSwitch PlacementKind = "switch"
	// PlacementKindNetworkDevice is another network asset.
	PlacementKindNetworkDevice PlacementKind = "network_device"

	// ResourceKindDockerHost links an existing Docker host.
	ResourceKindDockerHost ResourceKind = "docker_host"
	// ResourceKindNASBinding links an existing network NAS binding.
	ResourceKindNASBinding ResourceKind = "nas_binding"

	// ActivityActive means a foreground signal inside the five-minute window.
	ActivityActive ActivityState = "active"
	// ActivityInactive means no recent foreground signal.
	ActivityInactive ActivityState = "inactive"
	// ActivityUnknown means activity evidence was unavailable.
	ActivityUnknown ActivityState = "unknown"

	// ShowcaseSourceAssistantMesh identifies published Heya assets.
	ShowcaseSourceAssistantMesh ShowcaseSource = "assistant_mesh"
	// ShowcaseSourceAppHosting identifies portal-visible hosted apps.
	ShowcaseSourceAppHosting ShowcaseSource = "app_hosting"

	MaxPlacements     = 500
	MaxRackUnits      = 60
	maxFloorNameRunes = 120
	maxLabelRunes     = 120
	ActivityWindow    = 5 * time.Minute
)

var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// FloorKind is the immutable physical floor category.
type FloorKind string

// PlacementKind is the category of a floor placement.
type PlacementKind string

// ResourceKind is an existing resource type that may be linked from a placement.
type ResourceKind string

// ActivityState is the activity evidence for an assigned person.
type ActivityState string

// ShowcaseSource is a source whose existing visibility rules populate a seat showcase.
type ShowcaseSource string

// Placement is one map element. ResourceStatus and ResourceHref are derived for
// the caller and are never persisted.
type Placement struct {
	ID             string        `json:"id"`
	Label          string        `json:"label"`
	Kind           PlacementKind `json:"kind"`
	X              float64       `json:"x"`
	Y              float64       `json:"y"`
	UserID         string        `json:"userId,omitempty"`
	RackID         string        `json:"rackId,omitempty"`
	RackUnits      int           `json:"rackUnits,omitempty"`
	StartUnit      int           `json:"startUnit,omitempty"`
	UnitHeight     int           `json:"unitHeight,omitempty"`
	ResourceKind   ResourceKind  `json:"resourceKind,omitempty"`
	ResourceID     string        `json:"resourceId,omitempty"`
	ResourceStatus string        `json:"-"`
	ResourceHref   string        `json:"-"`
}

// Person is a bounded active employee projection.
type Person struct {
	UserID      string        `json:"userId"`
	DisplayName string        `json:"displayName"`
	AvatarURL   string        `json:"avatarUrl,omitempty"`
	Activity    ActivityState `json:"activity"`
}

// Floor is the editable floor aggregate.
type Floor struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Kind       FloorKind   `json:"kind"`
	Version    int         `json:"version"`
	Width      float64     `json:"width"`
	Depth      float64     `json:"depth"`
	Placements []Placement `json:"placements"`
	People     []Person    `json:"people"`
}

// FloorSummary is the list projection.
type FloorSummary struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    FloorKind `json:"kind"`
	Version int       `json:"version"`
}

// KnowledgeItem is a published skill or experience card.
type KnowledgeItem struct {
	ID      string
	Title   string
	Summary string
}

// Demo is a portal-visible hosted app entry.
type Demo struct {
	ID        string
	Title     string
	AccessURL string
}

// Showcase is the seat occupant's published output.
type Showcase struct {
	Skills             []KnowledgeItem
	ExperienceCards    []KnowledgeItem
	Demos              []Demo
	UnavailableSources []ShowcaseSource
}

// ResourceLocation identifies where a mapped resource is placed.
type ResourceLocation struct {
	FloorID     string
	PlacementID string
}

// ValidateFloorID checks the URL-safe path identifier.
func ValidateFloorID(id string) error {
	if !identifierPattern.MatchString(strings.TrimSpace(id)) {
		return fmt.Errorf("%w: floor id is not URL-safe", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateNewFloorID(id string, kind FloorKind) error {
	prefix := "office-"
	if kind == FloorKindMachineRoom {
		prefix = "room-"
	}
	if !strings.HasPrefix(id, prefix) || len(id) == len(prefix) {
		return fmt.Errorf("%w: new %s floor id must start with %s and include a suffix", apperrors.ErrInvalidArgument, kind, prefix)
	}
	return nil
}

// ValidatePlacementID checks the URL-safe placement identifier.
func ValidatePlacementID(id string) error {
	if !identifierPattern.MatchString(strings.TrimSpace(id)) {
		return fmt.Errorf("%w: placement id is not URL-safe", apperrors.ErrInvalidArgument)
	}
	return nil
}

// NormalizeFloor validates and normalizes a floor input.
func NormalizeFloor(floor Floor) (Floor, error) {
	floor.ID = strings.TrimSpace(floor.ID)
	floor.Name = strings.TrimSpace(floor.Name)
	if err := ValidateFloorID(floor.ID); err != nil {
		return Floor{}, err
	}
	if floor.Name == "" || utf8.RuneCountInString(floor.Name) > maxFloorNameRunes {
		return Floor{}, fmt.Errorf("%w: floor name must contain 1..%d characters", apperrors.ErrInvalidArgument, maxFloorNameRunes)
	}
	if !floor.Kind.Valid() {
		return Floor{}, fmt.Errorf("%w: unknown floor kind", apperrors.ErrInvalidArgument)
	}
	if !validDimension(floor.Width) || !validDimension(floor.Depth) {
		return Floor{}, fmt.Errorf("%w: floor dimensions must be positive finite meters", apperrors.ErrInvalidArgument)
	}
	if len(floor.Placements) > MaxPlacements {
		return Floor{}, fmt.Errorf("%w: at most %d placements are allowed", apperrors.ErrInvalidArgument, MaxPlacements)
	}
	placements := make([]Placement, len(floor.Placements))
	for index, placement := range floor.Placements {
		normalized, err := normalizePlacement(placement)
		if err != nil {
			return Floor{}, err
		}
		if !floor.Kind.allowsPlacement(normalized.Kind) {
			return Floor{}, fmt.Errorf("%w: %s placements are not allowed on %s floors", apperrors.ErrInvalidArgument, normalized.Kind, floor.Kind)
		}
		placements[index] = normalized
	}
	floor.Placements = placements
	if err := validatePlacements(placements); err != nil {
		return Floor{}, err
	}
	return floor, nil
}

func normalizePlacement(placement Placement) (Placement, error) {
	placement.ID = strings.TrimSpace(placement.ID)
	placement.Label = strings.TrimSpace(placement.Label)
	placement.UserID = strings.TrimSpace(placement.UserID)
	placement.RackID = strings.TrimSpace(placement.RackID)
	placement.ResourceID = strings.TrimSpace(placement.ResourceID)
	if err := ValidatePlacementID(placement.ID); err != nil {
		return Placement{}, err
	}
	if placement.Label == "" || utf8.RuneCountInString(placement.Label) > maxLabelRunes {
		return Placement{}, fmt.Errorf("%w: placement label must contain 1..%d characters", apperrors.ErrInvalidArgument, maxLabelRunes)
	}
	if !placement.Kind.Valid() {
		return Placement{}, fmt.Errorf("%w: unknown placement kind", apperrors.ErrInvalidArgument)
	}
	if !validCoordinate(placement.X) || !validCoordinate(placement.Y) {
		return Placement{}, fmt.Errorf("%w: placement coordinates must be nonnegative finite meters", apperrors.ErrInvalidArgument)
	}
	if placement.UserID != "" && placement.Kind != PlacementKindSeat {
		return Placement{}, fmt.Errorf("%w: only seats may reference a person", apperrors.ErrInvalidArgument)
	}
	if placement.ResourceKind == "" && placement.ResourceID != "" || placement.ResourceKind != "" && placement.ResourceID == "" {
		return Placement{}, fmt.Errorf("%w: resource kind and id must be supplied together", apperrors.ErrInvalidArgument)
	}
	if placement.ResourceKind != "" {
		if !placement.ResourceKind.Valid() {
			return Placement{}, fmt.Errorf("%w: unknown resource kind", apperrors.ErrInvalidArgument)
		}
		if !placement.ResourceKind.allowsPlacement(placement.Kind) {
			return Placement{}, fmt.Errorf("%w: %s cannot be mapped to a %s placement", apperrors.ErrInvalidArgument, placement.ResourceKind, placement.Kind)
		}
	}
	return placement, nil
}

func validatePlacements(placements []Placement) error {
	racks, err := indexAndValidatePlacements(placements)
	if err != nil {
		return err
	}
	if err := validateRackMountings(placements, racks); err != nil {
		return err
	}
	return validateRackUnitOverlaps(placements, racks)
}

func indexAndValidatePlacements(placements []Placement) (map[string]Placement, error) {
	ids := make(map[string]struct{}, len(placements))
	seats := make(map[string]struct{}, len(placements))
	resources := make(map[string]struct{}, len(placements))
	racks := make(map[string]Placement, len(placements))
	for _, placement := range placements {
		if _, exists := ids[placement.ID]; exists {
			return nil, fmt.Errorf("%w: placement ids must be unique", apperrors.ErrInvalidArgument)
		}
		ids[placement.ID] = struct{}{}
		if err := validateRackPlacement(placement, racks); err != nil {
			return nil, err
		}
		if err := validateSeatOccupant(placement, seats); err != nil {
			return nil, err
		}
		if err := validateResourceMapping(placement, resources); err != nil {
			return nil, err
		}
	}
	return racks, nil
}

func validateRackPlacement(placement Placement, racks map[string]Placement) error {
	if placement.Kind != PlacementKindRack {
		if placement.RackUnits != 0 {
			return fmt.Errorf("%w: rack units are only valid for racks", apperrors.ErrInvalidArgument)
		}
		return nil
	}
	if placement.RackUnits < 1 || placement.RackUnits > MaxRackUnits {
		return fmt.Errorf("%w: rack units must be between 1 and %d", apperrors.ErrInvalidArgument, MaxRackUnits)
	}
	if placement.RackID != "" || placement.StartUnit != 0 || placement.UnitHeight != 0 {
		return fmt.Errorf("%w: racks cannot be mounted inside another rack", apperrors.ErrInvalidArgument)
	}
	racks[placement.ID] = placement
	return nil
}

func validateSeatOccupant(placement Placement, seats map[string]struct{}) error {
	if placement.UserID == "" {
		return nil
	}
	if placement.Kind != PlacementKindSeat {
		return fmt.Errorf("%w: only seats may reference a person", apperrors.ErrInvalidArgument)
	}
	if _, exists := seats[placement.UserID]; exists {
		return fmt.Errorf("%w: a person may only occupy one seat on a floor", apperrors.ErrInvalidArgument)
	}
	seats[placement.UserID] = struct{}{}
	return nil
}

func validateResourceMapping(placement Placement, resources map[string]struct{}) error {
	if placement.ResourceKind == "" {
		return nil
	}
	key := string(placement.ResourceKind) + ":" + placement.ResourceID
	if _, exists := resources[key]; exists {
		return fmt.Errorf("%w: a resource may only be mapped once per floor", apperrors.ErrInvalidArgument)
	}
	resources[key] = struct{}{}
	return nil
}

func validateRackMountings(placements []Placement, racks map[string]Placement) error {
	for index := range placements {
		placement := placements[index]
		if placement.Kind == PlacementKindRack {
			continue
		}
		if placement.RackID == "" {
			if placement.StartUnit != 0 || placement.UnitHeight != 0 {
				return fmt.Errorf("%w: rack units require a parent rack", apperrors.ErrInvalidArgument)
			}
			continue
		}
		rack, exists := racks[placement.RackID]
		if !exists {
			return fmt.Errorf("%w: parent rack does not exist on this floor", apperrors.ErrInvalidArgument)
		}
		if !fitsInsideRack(placement, rack) {
			return fmt.Errorf("%w: rack-mounted units must fit inside the parent rack", apperrors.ErrInvalidArgument)
		}
		placements[index].X = rack.X
		placements[index].Y = rack.Y
	}
	return nil
}

func fitsInsideRack(placement, rack Placement) bool {
	return placement.StartUnit >= 1 &&
		placement.StartUnit <= rack.RackUnits &&
		placement.UnitHeight >= 1 &&
		placement.UnitHeight <= rack.RackUnits-placement.StartUnit+1
}

func validateRackUnitOverlaps(placements []Placement, racks map[string]Placement) error {
	for rackID := range racks {
		mounted := make([]Placement, 0, 4)
		for _, placement := range placements {
			if placement.RackID == rackID {
				mounted = append(mounted, placement)
			}
		}
		sort.Slice(mounted, func(i, j int) bool {
			if mounted[i].StartUnit != mounted[j].StartUnit {
				return mounted[i].StartUnit < mounted[j].StartUnit
			}
			return mounted[i].ID < mounted[j].ID
		})
		for index := 1; index < len(mounted); index++ {
			if mounted[index].StartUnit <= intervalEnd(mounted[index-1]) {
				return fmt.Errorf("%w: rack-mounted units must not overlap", apperrors.ErrInvalidArgument)
			}
		}
	}
	return nil
}

func intervalEnd(placement Placement) int {
	return placement.StartUnit + placement.UnitHeight - 1
}

// Valid reports whether the floor kind is known.
func (kind FloorKind) Valid() bool {
	return kind == FloorKindOffice || kind == FloorKindMachineRoom
}

func (kind FloorKind) allowsPlacement(placement PlacementKind) bool {
	if kind == FloorKindOffice {
		return placement == PlacementKindSeat
	}
	switch placement {
	case PlacementKindRack, PlacementKindServer, PlacementKindSwitch, PlacementKindNetworkDevice:
		return kind == FloorKindMachineRoom
	default:
		return false
	}
}

// Valid reports whether the placement kind is known.
func (kind PlacementKind) Valid() bool {
	switch kind {
	case PlacementKindSeat, PlacementKindRack, PlacementKindServer, PlacementKindSwitch, PlacementKindNetworkDevice:
		return true
	default:
		return false
	}
}

// Valid reports whether the resource kind is known.
func (kind ResourceKind) Valid() bool {
	return kind == ResourceKindDockerHost || kind == ResourceKindNASBinding
}

func (kind ResourceKind) allowsPlacement(placement PlacementKind) bool {
	switch kind {
	case ResourceKindDockerHost:
		return placement == PlacementKindServer
	case ResourceKindNASBinding:
		return placement == PlacementKindSwitch || placement == PlacementKindNetworkDevice
	default:
		return false
	}
}

func validDimension(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0
}

func validCoordinate(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}
