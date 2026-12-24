package spacemap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	searchResultLimit     = 20
	showcaseItemLimit     = 12
	showcaseDemoLimit     = 24
	showcaseSourceTimeout = 2 * time.Second
	activityTouchGap      = 30 * time.Second
)

// Repository persists floors, activity signals, and people projections.
type Repository interface {
	ListFloors(context.Context) ([]Floor, error)
	GetFloor(context.Context, string) (Floor, error)
	SaveFloor(context.Context, Floor, bool, int) (Floor, error)
	SearchPeople(context.Context, string, int) ([]Person, error)
	ActivePeople(context.Context, []string) (map[string]Person, error)
	ActivityAt(context.Context, []string) (map[string]time.Time, error)
	TouchActivity(context.Context, string, time.Time, time.Duration) error
	LocateResource(context.Context, ResourceKind, string) (ResourceLocation, bool, error)
}

// ResourceResolver reports the existing visibility and status of a linked resource.
type ResourceResolver interface {
	Status(context.Context, domainidentity.Principal, ResourceKind, string) (string, bool, error)
}

// KnowledgeSource projects published assistant mesh assets by author.
type KnowledgeSource interface {
	PublishedByAuthor(context.Context, domainidentity.Principal, string) ([]KnowledgeAsset, error)
}

// DemoSource projects portal-visible hosted apps by author.
type DemoSource interface {
	DemosByAuthor(context.Context, domainidentity.Principal, string) ([]Demo, error)
}

// AuditRecorder writes floor changes and organization visit access receipts.
type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

// Service implements the portal space map behavior.
type Service struct {
	repo        Repository
	permissions *appaccess.PermissionResolver
	resources   ResourceResolver
	knowledge   KnowledgeSource
	demos       DemoSource
	visits      AssistantVisitSource
	seatMapAI   SeatMapAIConverter
	auditor     AuditRecorder
	now         func() time.Time
}

// New creates the space map service.
func New(repo Repository, permissions *appaccess.PermissionResolver, resources ResourceResolver, knowledge KnowledgeSource, demos DemoSource, auditor AuditRecorder, visits AssistantVisitSource) *Service {
	return &Service{
		repo: repo, permissions: permissions, resources: resources, knowledge: knowledge, demos: demos, auditor: auditor, visits: visits,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// ListFloors returns visible floor summaries with independent management and
// machine-room visibility flags.
func (s *Service) ListFloors(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext) ([]FloorSummary, bool, bool, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return nil, false, false, err
	}
	canManage, canViewMachineRoom := s.capabilities(ctx, principal)
	if s.repo == nil {
		return nil, canManage, canViewMachineRoom, apperrors.ErrServiceUnavailable
	}
	floors, err := s.repo.ListFloors(ctx)
	if err != nil {
		return nil, canManage, canViewMachineRoom, err
	}
	summaries := make([]FloorSummary, 0, len(floors))
	for _, floor := range floors {
		if floor.Kind == FloorKindMachineRoom && !canViewMachineRoom {
			continue
		}
		summaries = append(summaries, FloorSummary{ID: floor.ID, Name: floor.Name, Kind: floor.Kind, Version: floor.Version})
	}
	return summaries, canManage, canViewMachineRoom, nil
}

// GetFloor returns a visible floor projection.
func (s *Service) GetFloor(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext, floorID string) (Floor, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return Floor{}, err
	}
	floor, err := s.loadVisibleFloor(ctx, principal, floorID)
	if err != nil {
		return Floor{}, err
	}
	return s.viewFloor(ctx, principal, floor), nil
}

// SaveFloor creates a floor when version is zero, otherwise applies a
// revision-checked update. The path floor id is authoritative.
func (s *Service) SaveFloor(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext, floorID string, input Floor) (Floor, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return Floor{}, err
	}
	canManage, canViewMachineRoom := s.capabilities(ctx, principal)
	if !canManage || input.Kind == FloorKindMachineRoom && !canViewMachineRoom {
		return Floor{}, apperrors.ErrAccessDenied
	}
	floorID = strings.TrimSpace(floorID)
	if err := ValidateFloorID(floorID); err != nil {
		return Floor{}, err
	}
	if input.Version < 0 {
		return Floor{}, fmt.Errorf("%w: version must not be negative", apperrors.ErrInvalidArgument)
	}
	create := input.Version == 0
	if create {
		if err := validateNewFloorID(floorID, input.Kind); err != nil {
			return Floor{}, err
		}
	}
	input.ID = floorID
	normalized, err := NormalizeFloor(input)
	if err != nil {
		return Floor{}, err
	}
	existing, err := s.floorForWrite(ctx, normalized, canViewMachineRoom)
	if err != nil {
		return Floor{}, err
	}
	if err := s.validateAssignedPeople(ctx, normalized); err != nil {
		return Floor{}, err
	}
	statusCache := newResourceStatusCache()
	if err := s.validateResourceBindings(ctx, principal, normalized, statusCache); err != nil {
		return Floor{}, err
	}
	s.preserveHiddenBindings(ctx, principal, existing.Placements, normalized.Placements, statusCache)
	expectedVersion := normalized.Version
	saved, err := s.repo.SaveFloor(ctx, normalized, create, expectedVersion)
	if err != nil {
		return Floor{}, err
	}
	s.recordAudit(ctx, principal, floorID, saved, create)
	return s.viewFloorWithCache(ctx, principal, saved, statusCache), nil
}

func (s *Service) floorForWrite(ctx context.Context, input Floor, canViewMachineRoom bool) (Floor, error) {
	existing, err := s.repo.GetFloor(ctx, input.ID)
	if errors.Is(err, apperrors.ErrNotFound) && input.Version == 0 {
		return Floor{}, nil
	}
	if err != nil {
		return Floor{}, err
	}
	if existing.Kind == FloorKindMachineRoom && !canViewMachineRoom {
		return Floor{}, apperrors.ErrNotFound
	}
	if input.Version == 0 {
		return Floor{}, fmt.Errorf("%w: floor already exists", apperrors.ErrConflict)
	}
	if existing.Kind != input.Kind {
		return Floor{}, fmt.Errorf("%w: floor kind is immutable", apperrors.ErrConflict)
	}
	if existing.Version != input.Version {
		return Floor{}, fmt.Errorf("%w: floor revision is stale", apperrors.ErrConflict)
	}
	return existing, nil
}

// Showcase returns the occupant's published skills, experience cards, and
// hosted app demos. Source failures are isolated per source.
func (s *Service) Showcase(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext, floorID, seatID string) (Showcase, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return Showcase{}, err
	}
	if err := ValidatePlacementID(seatID); err != nil {
		return Showcase{}, err
	}
	floor, err := s.loadVisibleFloor(ctx, principal, floorID)
	if err != nil {
		return Showcase{}, err
	}
	seat, ok := placementByID(floor.Placements, seatID)
	if !ok || seat.Kind != PlacementKindSeat {
		return Showcase{}, apperrors.ErrNotFound
	}
	result := Showcase{Skills: []KnowledgeItem{}, ExperienceCards: []KnowledgeItem{}, Demos: []Demo{}, UnavailableSources: []ShowcaseSource{}}
	if strings.TrimSpace(seat.UserID) == "" {
		return result, nil
	}
	if _, err := s.authorizeOccupant(ctx, seat.UserID); err != nil {
		if ctx.Err() != nil {
			return Showcase{}, ctx.Err()
		}
		return result, nil
	}
	return s.showcaseForAuthor(ctx, principal, seat.UserID, result)
}

func (s *Service) showcaseForAuthor(ctx context.Context, principal domainidentity.Principal, author string, result Showcase) (Showcase, error) {
	var group sync.WaitGroup
	var items []KnowledgeAsset
	var demos []Demo
	knowledgeErr, demoErr := apperrors.ErrServiceUnavailable, apperrors.ErrServiceUnavailable
	if s.knowledge != nil {
		group.Go(func() {
			sourceCtx, cancel := context.WithTimeout(ctx, showcaseSourceTimeout)
			defer cancel()
			items, knowledgeErr = s.knowledge.PublishedByAuthor(sourceCtx, principal, author)
			if knowledgeErr == nil {
				knowledgeErr = sourceCtx.Err()
			}
		})
	}
	if s.demos != nil {
		group.Go(func() {
			sourceCtx, cancel := context.WithTimeout(ctx, showcaseSourceTimeout)
			defer cancel()
			demos, demoErr = s.demos.DemosByAuthor(sourceCtx, principal, author)
			if demoErr == nil {
				demoErr = sourceCtx.Err()
			}
		})
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return Showcase{}, err
	}
	if knowledgeErr != nil {
		result.UnavailableSources = append(result.UnavailableSources, ShowcaseSourceAssistantMesh)
	} else {
		for _, item := range items {
			switch item.Kind {
			case "skill":
				result.Skills = append(result.Skills, item.KnowledgeItem)
			case "experience_card":
				result.ExperienceCards = append(result.ExperienceCards, item.KnowledgeItem)
			}
		}
	}
	if demoErr != nil {
		result.UnavailableSources = append(result.UnavailableSources, ShowcaseSourceAppHosting)
	} else {
		result.Demos = append(result.Demos, demos...)
	}
	sortKnowledge(result.Skills)
	sortKnowledge(result.ExperienceCards)
	sort.Slice(result.Demos, func(i, j int) bool {
		if result.Demos[i].Title != result.Demos[j].Title {
			return result.Demos[i].Title < result.Demos[j].Title
		}
		return result.Demos[i].ID < result.Demos[j].ID
	})
	if len(result.Skills) > showcaseItemLimit {
		result.Skills = result.Skills[:showcaseItemLimit]
	}
	if len(result.ExperienceCards) > showcaseItemLimit {
		result.ExperienceCards = result.ExperienceCards[:showcaseItemLimit]
	}
	if len(result.Demos) > showcaseDemoLimit {
		result.Demos = result.Demos[:showcaseDemoLimit]
	}
	return result, nil
}

// SearchPeople returns bounded active employees for layout editors.
func (s *Service) SearchPeople(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext, query string) ([]Person, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return nil, err
	}
	canManage, _ := s.capabilities(ctx, principal)
	if !canManage {
		return nil, apperrors.ErrAccessDenied
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 100 {
		return nil, fmt.Errorf("%w: query must not exceed 100 characters", apperrors.ErrInvalidArgument)
	}
	people, err := s.repo.SearchPeople(ctx, query, searchResultLimit)
	if err != nil {
		return nil, err
	}
	return s.attachActivity(ctx, people), nil
}

// RecordActivity stores only the latest throttled foreground signal.
func (s *Service) RecordActivity(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext) error {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return err
	}
	return s.repo.TouchActivity(ctx, principal.UserID, s.now(), activityTouchGap)
}

// LocateResource finds a visible mapped resource without leaking unbound or
// inaccessible resources.
func (s *Service) LocateResource(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext, kind ResourceKind, resourceID string) (ResourceLocation, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return ResourceLocation{}, err
	}
	resourceID = strings.TrimSpace(resourceID)
	if !kind.Valid() || resourceID == "" || len(resourceID) > 128 {
		return ResourceLocation{}, apperrors.ErrNotFound
	}
	if _, visible, err := s.resourceStatus(ctx, principal, kind, resourceID); err != nil || !visible {
		return ResourceLocation{}, apperrors.ErrNotFound
	}
	location, found, err := s.repo.LocateResource(ctx, kind, resourceID)
	if err != nil {
		return ResourceLocation{}, err
	}
	if !found {
		return ResourceLocation{}, apperrors.ErrNotFound
	}
	floor, err := s.repo.GetFloor(ctx, location.FloorID)
	if err != nil {
		return ResourceLocation{}, apperrors.ErrNotFound
	}
	_, canViewMachineRoom := s.capabilities(ctx, principal)
	if floor.Kind == FloorKindMachineRoom && !canViewMachineRoom {
		return ResourceLocation{}, apperrors.ErrNotFound
	}
	return location, nil
}

// KnowledgeAsset is a published asset with its assistant mesh kind.
type KnowledgeAsset struct {
	Kind string
	KnowledgeItem
}

func (s *Service) authorizePortal(ctx context.Context, principal domainidentity.Principal, access domainidentity.AccessContext) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return apperrors.ErrUnauthorized
	}
	if access.SubjectType == "service_account" || access.TokenKind == "service_account_token" {
		return apperrors.ErrAccessDenied
	}
	if access.TokenKind != "" && access.TokenKind != "session_access" {
		return apperrors.ErrAccessDenied
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityPortalView)
}

func (s *Service) capabilities(ctx context.Context, principal domainidentity.Principal) (bool, bool) {
	canManage := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermSpaceMapLayoutsManage) == nil
	canViewMachineRoom := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermSpaceMapMachineRoomView) == nil
	return canManage, canViewMachineRoom
}

func (s *Service) loadVisibleFloor(ctx context.Context, principal domainidentity.Principal, floorID string) (Floor, error) {
	if err := ValidateFloorID(floorID); err != nil {
		return Floor{}, apperrors.ErrNotFound
	}
	floor, err := s.repo.GetFloor(ctx, floorID)
	if err != nil {
		return Floor{}, err
	}
	_, canViewMachineRoom := s.capabilities(ctx, principal)
	if floor.Kind == FloorKindMachineRoom && !canViewMachineRoom {
		return Floor{}, apperrors.ErrNotFound
	}
	return floor, nil
}

type resourceStatusKey struct {
	kind ResourceKind
	id   string
}

type resourceStatusEntry struct {
	status  string
	visible bool
	err     error
}

type resourceStatusCache map[resourceStatusKey]resourceStatusEntry

func newResourceStatusCache() resourceStatusCache {
	return make(resourceStatusCache)
}

func (s *Service) cachedResourceStatus(ctx context.Context, principal domainidentity.Principal, cache resourceStatusCache, kind ResourceKind, id string) (string, bool, error) {
	if cache == nil {
		return s.resourceStatus(ctx, principal, kind, id)
	}
	key := resourceStatusKey{kind: kind, id: id}
	if entry, ok := cache[key]; ok {
		return entry.status, entry.visible, entry.err
	}
	status, visible, err := s.resourceStatus(ctx, principal, kind, id)
	cache[key] = resourceStatusEntry{status: status, visible: visible, err: err}
	return status, visible, err
}

func (s *Service) viewFloor(ctx context.Context, principal domainidentity.Principal, floor Floor) Floor {
	return s.viewFloorWithCache(ctx, principal, floor, newResourceStatusCache())
}

func (s *Service) viewFloorWithCache(ctx context.Context, principal domainidentity.Principal, floor Floor, statusCache resourceStatusCache) Floor {
	view := floor
	view.Placements = append([]Placement(nil), floor.Placements...)
	if view.Placements == nil {
		view.Placements = []Placement{}
	}
	ids := make([]string, 0, 8)
	for _, placement := range view.Placements {
		if placement.Kind == PlacementKindSeat && placement.UserID != "" {
			ids = append(ids, placement.UserID)
		}
	}
	people, err := s.repo.ActivePeople(ctx, ids)
	if err != nil {
		people = map[string]Person{}
	}
	items := make([]Person, 0, len(people))
	for _, person := range people {
		items = append(items, person)
	}
	items = s.attachActivity(ctx, items)
	activity := make(map[string]ActivityState, len(items))
	for _, person := range items {
		activity[person.UserID] = person.Activity
	}
	for index := range view.Placements {
		placement := view.Placements[index]
		if placement.Kind == PlacementKindSeat && placement.UserID != "" {
			if _, ok := activity[placement.UserID]; !ok {
				view.Placements[index].UserID = ""
			}
		}
		if placement.ResourceKind == "" || placement.ResourceID == "" {
			continue
		}
		status, visible, lookupErr := s.cachedResourceStatus(ctx, principal, statusCache, placement.ResourceKind, placement.ResourceID)
		if lookupErr != nil || !visible {
			view.Placements[index].ResourceKind = ""
			view.Placements[index].ResourceID = ""
			view.Placements[index].ResourceStatus = ""
			view.Placements[index].ResourceHref = ""
			continue
		}
		view.Placements[index].ResourceStatus = status
		view.Placements[index].ResourceHref = resourceHref(placement.ResourceKind, placement.ResourceID)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DisplayName != items[j].DisplayName {
			return items[i].DisplayName < items[j].DisplayName
		}
		return items[i].UserID < items[j].UserID
	})
	view.People = items
	if view.People == nil {
		view.People = []Person{}
	}
	return view
}

func (s *Service) attachActivity(ctx context.Context, people []Person) []Person {
	if len(people) == 0 {
		return []Person{}
	}
	ids := make([]string, 0, len(people))
	for _, person := range people {
		ids = append(ids, person.UserID)
	}
	activity, err := s.repo.ActivityAt(ctx, ids)
	if err != nil {
		for index := range people {
			people[index].Activity = ActivityUnknown
		}
		return people
	}
	now := s.now()
	for index := range people {
		last, ok := activity[people[index].UserID]
		switch {
		case !ok:
			people[index].Activity = ActivityInactive
		case !last.After(now) && now.Sub(last) <= ActivityWindow:
			people[index].Activity = ActivityActive
		default:
			people[index].Activity = ActivityInactive
		}
	}
	return people
}

func (s *Service) authorizeOccupant(ctx context.Context, userID string) (Person, error) {
	people, err := s.repo.ActivePeople(ctx, []string{userID})
	if err != nil {
		return Person{}, err
	}
	person, ok := people[userID]
	if !ok {
		return Person{}, apperrors.ErrNotFound
	}
	return person, nil
}

func (s *Service) preserveHiddenBindings(ctx context.Context, principal domainidentity.Principal, existing, input []Placement, statusCache resourceStatusCache) {
	if len(existing) == 0 || len(input) == 0 {
		return
	}
	type binding struct {
		kind ResourceKind
		id   string
	}
	inputByID := make(map[string]*Placement, len(input))
	assigned := make(map[binding]struct{})
	for index := range input {
		placement := &input[index]
		inputByID[placement.ID] = placement
		if placement.ResourceKind != "" {
			assigned[binding{placement.ResourceKind, placement.ResourceID}] = struct{}{}
		}
	}
	for _, stored := range existing {
		if stored.ResourceKind == "" || stored.ResourceID == "" {
			continue
		}
		next := inputByID[stored.ID]
		if next == nil || next.ResourceKind != "" || !stored.ResourceKind.allowsPlacement(next.Kind) {
			continue
		}
		if _, reassigned := assigned[binding{stored.ResourceKind, stored.ResourceID}]; reassigned {
			continue
		}
		// Reads also redact bindings when status resolution fails.
		if _, visible, err := s.cachedResourceStatus(ctx, principal, statusCache, stored.ResourceKind, stored.ResourceID); err != nil || !visible {
			next.ResourceKind = stored.ResourceKind
			next.ResourceID = stored.ResourceID
		}
	}
}

func (s *Service) validateAssignedPeople(ctx context.Context, floor Floor) error {
	ids := make([]string, 0, 8)
	for _, placement := range floor.Placements {
		if placement.Kind == PlacementKindSeat && placement.UserID != "" {
			ids = append(ids, placement.UserID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	people, err := s.repo.ActivePeople(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, ok := people[id]; !ok {
			return fmt.Errorf("%w: seat assignee is not an active employee", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func (s *Service) validateResourceBindings(ctx context.Context, principal domainidentity.Principal, floor Floor, statusCache resourceStatusCache) error {
	for _, placement := range floor.Placements {
		if placement.ResourceKind == "" || placement.ResourceID == "" {
			continue
		}
		_, visible, err := s.cachedResourceStatus(ctx, principal, statusCache, placement.ResourceKind, placement.ResourceID)
		if err != nil {
			return err
		}
		if !visible {
			return fmt.Errorf("%w: linked resource is not accessible", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func (s *Service) resourceStatus(ctx context.Context, principal domainidentity.Principal, kind ResourceKind, id string) (string, bool, error) {
	if s.resources == nil {
		return "", false, nil
	}
	status, visible, err := s.resources.Status(ctx, principal, kind, id)
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return status, visible, nil
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, floorID string, saved Floor, create bool) {
	if s.auditor == nil {
		return
	}
	action := "spacemap.floor.update"
	if create {
		action = "spacemap.floor.create"
	}
	meta := requestctx.FromContext(ctx)
	err := s.auditor.Record(ctx, domainaudit.Entry{
		ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
		ResourceKind: "SpaceMapFloor", ResourceName: floorID, Action: action, Result: "success",
		Summary: "Space map floor saved", RequestPath: meta.Path, RequestMethod: meta.Method,
		RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		Metadata:  map[string]any{"version": saved.Version, "placementCount": len(saved.Placements)},
		CreatedAt: s.now(),
	})
	if err != nil {
		slog.WarnContext(ctx, "failed to record space map save", "floor_id", floorID, "action", action)
	}
}

func resourceHref(kind ResourceKind, id string) string {
	switch kind {
	case ResourceKindDockerHost:
		return "/compute/runtimes/hosts/" + url.PathEscape(id)
	case ResourceKindNASBinding:
		return "/network-access/nas-bindings?bindingId=" + url.QueryEscape(id)
	default:
		return ""
	}
}

func placementByID(placements []Placement, id string) (Placement, bool) {
	for _, placement := range placements {
		if placement.ID == id {
			return placement, true
		}
	}
	return Placement{}, false
}

func sortKnowledge(items []KnowledgeItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].ID < items[j].ID
	})
}
