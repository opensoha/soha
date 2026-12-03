package spacemap

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type staticRoles struct {
	matrix map[string][]string
}

func (s staticRoles) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

func testAccess() domainidentity.AccessContext {
	return domainidentity.AccessContext{TokenKind: "session_access", SubjectType: "user", SubjectID: "user-1"}
}

func testPrincipal(userID string) domainidentity.Principal {
	return domainidentity.Principal{UserID: userID, UserName: "Test " + userID, Roles: []string{"tester"}}
}

func newServiceForTest(repo Repository, permissions []string, resources ResourceResolver, knowledge KnowledgeSource, demos DemoSource, auditor AuditRecorder) *Service {
	resolver := appaccess.NewPermissionResolver(staticRoles{matrix: map[string][]string{"tester": permissions}})
	return New(repo, resolver, resources, knowledge, demos, auditor, nil)
}

// fakeRepo is an in-memory Repository that mirrors persistence semantics for a
// single process. Cross-floor uniqueness is enforced in PostgreSQL and is not
// modeled here.
type fakeRepo struct {
	floors      map[string]Floor
	people      map[string]Person
	activity    map[string]time.Time
	activityErr error
	location    map[string]ResourceLocation
	floorReads  int
	searchLimit int
	touched     map[string]time.Time
	touchGap    time.Duration
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		floors:   map[string]Floor{},
		people:   map[string]Person{},
		activity: map[string]time.Time{},
		location: map[string]ResourceLocation{},
		touched:  map[string]time.Time{},
	}
}

func (r *fakeRepo) ListFloors(context.Context) ([]Floor, error) {
	floors := make([]Floor, 0, len(r.floors))
	for _, floor := range r.floors {
		floors = append(floors, floor)
	}
	sort.Slice(floors, func(i, j int) bool { return floors[i].ID < floors[j].ID })
	return floors, nil
}

func (r *fakeRepo) GetFloor(_ context.Context, id string) (Floor, error) {
	r.floorReads++
	floor, ok := r.floors[id]
	if !ok {
		return Floor{}, apperrors.ErrNotFound
	}
	return floor, nil
}

func (r *fakeRepo) SaveFloor(_ context.Context, floor Floor, create bool, expectedVersion int) (Floor, error) {
	existing, ok := r.floors[floor.ID]
	if create {
		if ok {
			return Floor{}, fmt.Errorf("%w: floor already exists", apperrors.ErrConflict)
		}
		floor.Version = 1
	} else {
		if !ok {
			return Floor{}, apperrors.ErrNotFound
		}
		if existing.Version != expectedVersion {
			return Floor{}, fmt.Errorf("%w: floor revision is stale", apperrors.ErrConflict)
		}
		floor.Version = expectedVersion + 1
	}
	r.floors[floor.ID] = floor
	return floor, nil
}

func (r *fakeRepo) SearchPeople(_ context.Context, query string, limit int) ([]Person, error) {
	r.searchLimit = limit
	result := make([]Person, 0, len(r.people))
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, person := range r.people {
		if needle != "" && !strings.Contains(strings.ToLower(person.DisplayName), needle) {
			continue
		}
		result = append(result, person)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UserID < result[j].UserID })
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (r *fakeRepo) ActivePeople(_ context.Context, ids []string) (map[string]Person, error) {
	people := make(map[string]Person, len(ids))
	for _, id := range ids {
		if person, ok := r.people[id]; ok {
			people[id] = person
		}
	}
	return people, nil
}

func (r *fakeRepo) ActivityAt(_ context.Context, ids []string) (map[string]time.Time, error) {
	if r.activityErr != nil {
		return nil, r.activityErr
	}
	result := make(map[string]time.Time, len(ids))
	for _, id := range ids {
		if at, ok := r.activity[id]; ok {
			result[id] = at
		}
	}
	return result, nil
}

func (r *fakeRepo) TouchActivity(_ context.Context, userID string, now time.Time, gap time.Duration) error {
	r.touched[userID] = now
	r.touchGap = gap
	return nil
}

func (r *fakeRepo) LocateResource(_ context.Context, kind ResourceKind, resourceID string) (ResourceLocation, bool, error) {
	location, ok := r.location[string(kind)+":"+resourceID]
	return location, ok, nil
}

type fakeResources struct {
	status  map[string]string
	visible map[string]bool
	err     map[string]error
}

func (f fakeResources) Status(_ context.Context, _ domainidentity.Principal, kind ResourceKind, id string) (string, bool, error) {
	key := string(kind) + ":" + id
	if err, ok := f.err[key]; ok {
		return "", false, err
	}
	if !f.visible[key] {
		return "", false, nil
	}
	return f.status[key], true, nil
}

type fakeKnowledge struct {
	assets          []KnowledgeAsset
	err             error
	waitForDeadline bool
}

func (f fakeKnowledge) PublishedByAuthor(ctx context.Context, _ domainidentity.Principal, _ string) ([]KnowledgeAsset, error) {
	if f.waitForDeadline {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.assets, f.err
}

type fakeDemos struct {
	demos []Demo
	err   error
	delay time.Duration
}

func (f fakeDemos) DemosByAuthor(ctx context.Context, _ domainidentity.Principal, _ string) ([]Demo, error) {
	if f.delay != 0 {
		timer := time.NewTimer(f.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.demos, f.err
}

type fakeAuditor struct {
	entries []string
}

func (f *fakeAuditor) Record(_ context.Context, entry domainaudit.Entry) error {
	f.entries = append(f.entries, entry.Action)
	return nil
}

func officeFloor(id string) Floor {
	return Floor{ID: id, Name: "Floor " + id, Kind: FloorKindOffice, Version: 1, Width: 20, Depth: 12, Placements: []Placement{}}
}

func machineRoomFloor(id string) Floor {
	return Floor{ID: id, Name: "Room " + id, Kind: FloorKindMachineRoom, Version: 1, Width: 10, Depth: 8, Placements: []Placement{}}
}

func seatPlacement(id, userID string) Placement {
	return Placement{ID: id, Label: "Seat " + id, Kind: PlacementKindSeat, X: 1, Y: 1, UserID: userID}
}

func TestListFloorsRequiresPortalIdentity(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()

	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView}, nil, nil, nil, nil)
	if _, _, _, err := svc.ListFloors(ctx, domainidentity.Principal{}, testAccess()); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("empty principal error = %v, want unauthorized", err)
	}
	if _, _, _, err := svc.ListFloors(ctx, testPrincipal("user-1"), domainidentity.AccessContext{SubjectType: "service_account"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("service account error = %v, want access denied", err)
	}
	if _, _, _, err := svc.ListFloors(ctx, testPrincipal("user-1"), domainidentity.AccessContext{TokenKind: "service_account_token"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("service account token error = %v, want access denied", err)
	}
	if _, _, _, err := svc.ListFloors(ctx, testPrincipal("user-1"), domainidentity.AccessContext{TokenKind: "personal_access_token"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("non-session token error = %v, want access denied", err)
	}

	noPortal := newServiceForTest(repo, []string{appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	if _, _, _, err := noPortal.ListFloors(ctx, testPrincipal("user-1"), testAccess()); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("missing portal permission error = %v, want access denied", err)
	}
}

func TestMachineRoomVisibilityIsIndependentOfManagement(t *testing.T) {
	repo := newFakeRepo()
	repo.floors["office-a"] = officeFloor("office-a")
	repo.floors["room-a"] = machineRoomFloor("room-a")
	ctx := context.Background()

	manager := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	floors, canManage, canView, err := manager.ListFloors(ctx, testPrincipal("mgr"), testAccess())
	if err != nil {
		t.Fatalf("manager list floors: %v", err)
	}
	if !canManage || canView {
		t.Fatalf("manager flags = manage:%t view:%t, want true/false", canManage, canView)
	}
	if len(floors) != 1 || floors[0].ID != "office-a" {
		t.Fatalf("manager floors = %#v, want only office-a", floors)
	}
	if _, err := manager.GetFloor(ctx, testPrincipal("mgr"), testAccess(), "room-a"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("machine room read error = %v, want not found", err)
	}

	viewer := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapMachineRoomView}, nil, nil, nil, nil)
	floors, canManage, canView, err = viewer.ListFloors(ctx, testPrincipal("viewer"), testAccess())
	if err != nil {
		t.Fatalf("viewer list floors: %v", err)
	}
	if canManage || !canView {
		t.Fatalf("viewer flags = manage:%t view:%t, want false/true", canManage, canView)
	}
	if len(floors) != 2 {
		t.Fatalf("viewer floors = %d, want 2", len(floors))
	}
	if _, err := viewer.SaveFloor(ctx, testPrincipal("viewer"), testAccess(), "office-a", Floor{Name: "Floor", Kind: FloorKindOffice, Version: 1, Width: 20, Depth: 12}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("viewer save error = %v, want access denied", err)
	}

	both := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapMachineRoomView, appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	if _, canManage, canView, err = both.ListFloors(ctx, testPrincipal("both"), testAccess()); err != nil || !canManage || !canView {
		t.Fatalf("both flags = manage:%t view:%t err:%v, want true/true", canManage, canView, err)
	}
}

func TestSaveFloorGuardsRoomLookups(t *testing.T) {
	repo := newFakeRepo()
	repo.floors["room-a"] = machineRoomFloor("room-a")
	manager := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	tests := []struct {
		name    string
		id      string
		kind    FloorKind
		version int
		wantErr error
		reads   int
	}{
		{name: "room create existing", id: "room-a", kind: FloorKindMachineRoom, wantErr: apperrors.ErrAccessDenied},
		{name: "room create absent", id: "room-b", kind: FloorKindMachineRoom, wantErr: apperrors.ErrAccessDenied},
		{name: "room update existing", id: "room-a", kind: FloorKindMachineRoom, version: 1, wantErr: apperrors.ErrAccessDenied},
		{name: "room update absent", id: "room-b", kind: FloorKindMachineRoom, version: 1, wantErr: apperrors.ErrAccessDenied},
		{name: "office create existing room id", id: "room-a", kind: FloorKindOffice, wantErr: apperrors.ErrInvalidArgument},
		{name: "office create absent room id", id: "room-b", kind: FloorKindOffice, wantErr: apperrors.ErrInvalidArgument},
		{name: "office create empty suffix", id: "office-", kind: FloorKindOffice, wantErr: apperrors.ErrInvalidArgument},
		{name: "office create overlong id", id: "office-" + strings.Repeat("a", 122), kind: FloorKindOffice, wantErr: apperrors.ErrInvalidArgument},
		{name: "office update existing room id", id: "room-a", kind: FloorKindOffice, version: 1, wantErr: apperrors.ErrNotFound, reads: 1},
		{name: "office update absent room id", id: "room-b", kind: FloorKindOffice, version: 1, wantErr: apperrors.ErrNotFound, reads: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo.floorReads = 0
			input := Floor{Name: "Probe", Kind: tt.kind, Version: tt.version, Width: 5, Depth: 5}
			_, err := manager.SaveFloor(t.Context(), testPrincipal("mgr"), testAccess(), tt.id, input)
			if !errors.Is(err, tt.wantErr) || repo.floorReads != tt.reads {
				t.Fatalf("save error = %v, floor reads = %d, want %v and %d", err, repo.floorReads, tt.wantErr, tt.reads)
			}
		})
	}
}

func TestSaveFloorRevisionCreateAndKindConflicts(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()
	svc := newServiceForTest(repo, []string{
		appaccess.PermIdentityPortalView,
		appaccess.PermSpaceMapLayoutsManage,
		appaccess.PermSpaceMapMachineRoomView,
	}, nil, nil, nil, nil)
	principal := testPrincipal("mgr")
	access := testAccess()

	created, err := svc.SaveFloor(ctx, principal, access, "office-a", Floor{Name: "Main", Kind: FloorKindOffice, Width: 20, Depth: 12})
	if err != nil {
		t.Fatalf("create floor: %v", err)
	}
	if created.ID != "office-a" || created.Version != 1 {
		t.Fatalf("created floor = %#v, want id office-a version 1", created)
	}
	if _, err := svc.SaveFloor(ctx, principal, access, "office-a", Floor{Name: "Main", Kind: FloorKindOffice, Width: 20, Depth: 12}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("duplicate create error = %v, want conflict", err)
	}
	if _, err := svc.SaveFloor(ctx, principal, access, "office-a", Floor{Name: "Main", Kind: FloorKindOffice, Version: 7, Width: 20, Depth: 12}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale version error = %v, want conflict", err)
	}
	if _, err := svc.SaveFloor(ctx, principal, access, "office-a", Floor{Name: "Main", Kind: FloorKindMachineRoom, Version: 1, Width: 20, Depth: 12}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("kind change error = %v, want conflict", err)
	}
	repo.floors["floor-a"] = officeFloor("floor-a")
	updated, err := svc.SaveFloor(ctx, principal, access, "floor-a", Floor{Name: "Main 2", Kind: FloorKindOffice, Version: 1, Width: 25, Depth: 12})
	if err != nil {
		t.Fatalf("update floor: %v", err)
	}
	if updated.Version != 2 || updated.Name != "Main 2" {
		t.Fatalf("updated floor = %#v, want version 2 name Main 2", updated)
	}
	if _, err := svc.SaveFloor(ctx, principal, access, "missing", Floor{Name: "Missing", Kind: FloorKindOffice, Version: 3, Width: 20, Depth: 12}); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing update error = %v, want not found", err)
	}
	roomInput := Floor{Name: "Room", Kind: FloorKindMachineRoom, Width: 10, Depth: 8}
	if _, err := svc.SaveFloor(ctx, principal, access, "office-room", roomInput); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("room create with office prefix error = %v, want invalid argument", err)
	}
	if _, err := svc.SaveFloor(ctx, principal, access, "room-a", roomInput); err != nil {
		t.Fatalf("create room: %v", err)
	}
}

func TestNormalizeFloorValidationRules(t *testing.T) {
	server := func(id string) Placement {
		return Placement{ID: id, Label: id, Kind: PlacementKindServer, X: 2, Y: 2}
	}
	rack := Placement{ID: "rack-1", Label: "Rack", Kind: PlacementKindRack, X: 5, Y: 5, RackUnits: 42}
	mounted := func(id string, start, height int) Placement {
		p := server(id)
		p.RackID = "rack-1"
		p.StartUnit = start
		p.UnitHeight = height
		return p
	}
	base := func(placements ...Placement) Floor {
		return Floor{ID: "room-1", Name: "Room", Kind: FloorKindMachineRoom, Width: 20, Depth: 12, Placements: placements}
	}
	office := func(placements ...Placement) Floor {
		floor := officeFloor("office-1")
		floor.Placements = placements
		return floor
	}

	tests := []struct {
		name       string
		floor      Floor
		wantErr    bool
		wantRackXY bool
	}{
		{name: "standalone server with coordinates", floor: base(server("server-1"))},
		{name: "office accepts seats", floor: office(seatPlacement("seat-1", "user-1"))},
		{name: "office rejects equipment", floor: office(server("server-1")), wantErr: true},
		{name: "machine room rejects seats", floor: base(seatPlacement("seat-1", "user-1")), wantErr: true},
		{name: "seat cannot mount in a rack", floor: office(Placement{ID: "seat-1", Label: "Seat", Kind: PlacementKindSeat, RackID: "rack-1", StartUnit: 1, UnitHeight: 1}), wantErr: true},
		{name: "rack fits", floor: base(rack, mounted("server-1", 1, 2), mounted("server-2", 5, 3)), wantRackXY: true},
		{name: "rack overlap", floor: base(rack, mounted("server-1", 1, 3), mounted("server-2", 3, 2)), wantErr: true},
		{name: "rack bounds exceeded", floor: base(rack, mounted("server-1", 42, 2)), wantErr: true},
		{name: "rack start overflow", floor: base(rack, mounted("server-1", math.MaxInt, 2)), wantErr: true},
		{name: "rack height overflow", floor: base(rack, mounted("server-1", 2, math.MaxInt)), wantErr: true},
		{name: "mounted without parent", floor: base(mounted("server-1", 1, 1)), wantErr: true},
		{name: "rack units too large", floor: base(Placement{ID: "rack-1", Label: "Rack", Kind: PlacementKindRack, RackUnits: 61}), wantErr: true},
		{name: "rack units zero", floor: base(Placement{ID: "rack-1", Label: "Rack", Kind: PlacementKindRack}), wantErr: true},
		{name: "docker host wrong placement kind", floor: base(Placement{ID: "switch-1", Label: "Switch", Kind: PlacementKindSwitch, ResourceKind: ResourceKindDockerHost, ResourceID: "host-1"}), wantErr: true},
		{name: "nas binding wrong placement kind", floor: base(Placement{ID: "server-1", Label: "Server", Kind: PlacementKindServer, ResourceKind: ResourceKindNASBinding, ResourceID: "nas-1"}), wantErr: true},
		{name: "duplicate person seat", floor: office(seatPlacement("seat-1", "user-1"), seatPlacement("seat-2", "user-1")), wantErr: true},
		{name: "person only on seat", floor: base(Placement{ID: "server-1", Label: "Server", Kind: PlacementKindServer, UserID: "user-1"}), wantErr: true},
		{name: "duplicate resource binding", floor: base(server("server-1"), func() Placement {
			p := server("server-2")
			p.ResourceKind = ResourceKindDockerHost
			p.ResourceID = "host-1"
			return p
		}(), func() Placement {
			p := server("server-3")
			p.ResourceKind = ResourceKindDockerHost
			p.ResourceID = "host-1"
			return p
		}()), wantErr: true},
		{name: "negative coordinate", floor: office(Placement{ID: "seat-1", Label: "Seat", Kind: PlacementKindSeat, X: -1}), wantErr: true},
		{name: "zero dimension", floor: Floor{ID: "floor-1", Name: "Floor", Kind: FloorKindOffice, Width: 0, Depth: 12}, wantErr: true},
		{name: "unknown floor kind", floor: Floor{ID: "floor-1", Name: "Floor", Kind: "garage", Width: 20, Depth: 12}, wantErr: true},
		{name: "unsafe floor id", floor: Floor{ID: "floor/1", Name: "Floor", Kind: FloorKindOffice, Width: 20, Depth: 12}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			normalized, err := NormalizeFloor(tc.floor)
			if tc.wantErr {
				if !errors.Is(err, apperrors.ErrInvalidArgument) {
					t.Fatalf("error = %v, want invalid argument", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantRackXY {
				for _, placement := range normalized.Placements {
					if placement.RackID == "rack-1" && (placement.X != 5 || placement.Y != 5) {
						t.Fatalf("mounted placement geometry = (%v,%v), want (5,5)", placement.X, placement.Y)
					}
				}
			}
		})
	}

	tooMany := make([]Placement, MaxPlacements+1)
	for index := range tooMany {
		tooMany[index] = seatPlacement(fmt.Sprintf("seat-%d", index), "")
	}
	if _, err := NormalizeFloor(office(tooMany...)); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("too many placements error = %v, want invalid argument", err)
	}
}

func TestSaveFloorPreservesHiddenResourceBindings(t *testing.T) {
	physical := Placement{ID: "server-1", Label: "Server", Kind: PlacementKindServer, X: 3, Y: 3}
	stored := physical
	stored.ResourceKind, stored.ResourceID = ResourceKindDockerHost, "hidden-host"
	replacement := physical
	replacement.ResourceKind, replacement.ResourceID = ResourceKindDockerHost, "visible-host"
	otherKind := physical
	otherKind.Kind = PlacementKindSwitch
	permissions := []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage, appaccess.PermSpaceMapMachineRoomView}
	tests := []struct {
		name     string
		input    []Placement
		want     []Placement
		wantView []Placement
	}{
		{name: "retain omitted", input: []Placement{physical}, want: []Placement{stored}, wantView: []Placement{physical}},
		{name: "remove physical item"},
		{name: "replace with authorized link", input: []Placement{replacement}, want: []Placement{replacement}, wantView: []Placement{replacement}},
		{name: "change to incompatible kind", input: []Placement{otherKind}, want: []Placement{otherKind}, wantView: []Placement{otherKind}},
	}
	for _, lookupErr := range []error{nil, errors.New("resource lookup failed")} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s (lookup error: %v)", tt.name, lookupErr != nil), func(t *testing.T) {
				repo := newFakeRepo()
				floor := machineRoomFloor("room-a")
				floor.Placements = []Placement{stored}
				repo.floors[floor.ID] = floor
				resources := fakeResources{
					visible: map[string]bool{"docker_host:visible-host": true},
					err:     map[string]error{"docker_host:hidden-host": lookupErr},
				}
				svc := newServiceForTest(repo, permissions, resources, nil, nil, nil)
				floor.Placements = tt.input
				view, err := svc.SaveFloor(t.Context(), testPrincipal("mgr"), testAccess(), floor.ID, floor)
				if err != nil {
					t.Fatalf("save redacted floor: %v", err)
				}
				if got := repo.floors[floor.ID].Placements; !slices.Equal(got, tt.want) {
					t.Fatalf("stored placements = %#v, want %#v", got, tt.want)
				}
				if !slices.EqualFunc(view.Placements, tt.wantView, func(got, want Placement) bool {
					return got.Kind == want.Kind && got.ResourceKind == want.ResourceKind && got.ResourceID == want.ResourceID
				}) {
					t.Fatalf("projected placements = %#v, want bindings from %#v", view.Placements, tt.wantView)
				}
			})
		}
	}
}

func TestSaveFloorRequiresVisibleNewBinding(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	resources := fakeResources{visible: map[string]bool{"docker_host:visible-host": false}}
	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage, appaccess.PermSpaceMapMachineRoomView}, resources, nil, nil, nil)
	_, err := svc.SaveFloor(ctx, testPrincipal("mgr"), testAccess(), "room-a", Floor{
		Name: "Floor", Kind: FloorKindMachineRoom, Width: 20, Depth: 12,
		Placements: []Placement{{
			ID: "server-1", Label: "Server", Kind: PlacementKindServer, X: 1, Y: 1,
			ResourceKind: ResourceKindDockerHost, ResourceID: "visible-host",
		}},
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("inaccessible new binding error = %v, want invalid argument", err)
	}
}

func TestViewFloorSuppressesHiddenResourcesAndInactivePeople(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	floor := officeFloor("floor-a")
	floor.Placements = []Placement{
		seatPlacement("seat-1", "user-active"),
		seatPlacement("seat-2", "user-inactive"),
	}
	repo.floors["floor-a"] = floor
	room := machineRoomFloor("room-a")
	room.Placements = []Placement{
		{ID: "server-1", Label: "Server", Kind: PlacementKindServer, X: 3, Y: 3, ResourceKind: ResourceKindDockerHost, ResourceID: "visible-host"},
		{ID: "switch-1", Label: "Switch", Kind: PlacementKindSwitch, X: 4, Y: 4, ResourceKind: ResourceKindNASBinding, ResourceID: "hidden-nas"},
	}
	repo.floors["room-a"] = room
	repo.people["user-active"] = Person{UserID: "user-active", DisplayName: "Active User"}
	repo.activity["user-active"] = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	resources := fakeResources{
		status:  map[string]string{"docker_host:visible-host": "running", "nas_binding:hidden-nas": "active"},
		visible: map[string]bool{"docker_host:visible-host": true, "nas_binding:hidden-nas": false},
	}
	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapMachineRoomView}, resources, nil, nil, nil)
	svc.now = func() time.Time { return time.Date(2026, 12, 1, 10, 2, 0, 0, time.UTC) }

	view, err := svc.GetFloor(ctx, testPrincipal("viewer"), testAccess(), "floor-a")
	if err != nil {
		t.Fatalf("get floor: %v", err)
	}
	if len(view.People) != 1 || view.People[0].UserID != "user-active" || view.People[0].Activity != ActivityActive {
		t.Fatalf("people = %#v, want only active user", view.People)
	}
	seat, _ := placementByID(view.Placements, "seat-2")
	if seat.UserID != "" {
		t.Fatalf("inactive seat user = %q, want blank", seat.UserID)
	}
	view, err = svc.GetFloor(ctx, testPrincipal("viewer"), testAccess(), "room-a")
	if err != nil {
		t.Fatalf("get machine room: %v", err)
	}
	visible, _ := placementByID(view.Placements, "server-1")
	if visible.ResourceStatus != "running" || visible.ResourceHref != "/compute/runtimes/hosts/visible-host" {
		t.Fatalf("visible resource = %#v, want status and href", visible)
	}
	hidden, _ := placementByID(view.Placements, "switch-1")
	if hidden.ResourceKind != "" || hidden.ResourceID != "" || hidden.ResourceStatus != "" || hidden.ResourceHref != "" {
		t.Fatalf("hidden resource = %#v, want all binding fields suppressed", hidden)
	}
}

func TestShowcaseSourceIsolationAndOccupantRules(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	floor := officeFloor("floor-a")
	floor.Placements = []Placement{seatPlacement("seat-1", "user-1"), {ID: "rack-1", Label: "Rack", Kind: PlacementKindRack, X: 2, Y: 2, RackUnits: 10}}
	repo.floors["floor-a"] = floor
	repo.people["user-1"] = Person{UserID: "user-1", DisplayName: "User One"}
	repo.activity["user-1"] = time.Now().UTC()
	permissions := []string{appaccess.PermIdentityPortalView}

	knowledge := fakeKnowledge{assets: []KnowledgeAsset{
		{Kind: "skill", KnowledgeItem: KnowledgeItem{ID: "skill-1", Title: "Skill"}},
		{Kind: "experience_card", KnowledgeItem: KnowledgeItem{ID: "card-1", Title: "Card"}},
		{Kind: "other", KnowledgeItem: KnowledgeItem{ID: "ignored", Title: "Ignored"}},
	}}
	demos := fakeDemos{demos: []Demo{{ID: "demo-1", Title: "Demo", AccessURL: "/apps/demo-1"}}}
	svc := newServiceForTest(repo, permissions, nil, knowledge, demos, nil)

	result, err := svc.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-a", "seat-1")
	if err != nil {
		t.Fatalf("showcase: %v", err)
	}
	if len(result.Skills) != 1 || len(result.ExperienceCards) != 1 || len(result.Demos) != 1 || len(result.UnavailableSources) != 0 {
		t.Fatalf("showcase = %#v, want one of each and no unavailable sources", result)
	}

	knowledgeErr := newServiceForTest(repo, permissions, nil, fakeKnowledge{err: errors.New("mesh down")}, demos, nil)
	result, err = knowledgeErr.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-a", "seat-1")
	if err != nil {
		t.Fatalf("showcase with mesh error: %v", err)
	}
	if len(result.Skills) != 0 || len(result.Demos) != 1 || !containsSource(result.UnavailableSources, ShowcaseSourceAssistantMesh) {
		t.Fatalf("showcase with mesh error = %#v, want isolated assistant_mesh failure", result)
	}

	noSources := newServiceForTest(repo, permissions, nil, nil, nil, nil)
	result, err = noSources.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-a", "seat-1")
	if err != nil {
		t.Fatalf("showcase with no sources: %v", err)
	}
	if !slices.Equal(result.UnavailableSources, []ShowcaseSource{ShowcaseSourceAssistantMesh, ShowcaseSourceAppHosting}) {
		t.Fatalf("showcase unavailable = %#v, want Mesh followed by App Hosting", result.UnavailableSources)
	}

	emptySeatFloor := officeFloor("floor-b")
	emptySeatFloor.Placements = []Placement{seatPlacement("seat-empty", "")}
	repo.floors["floor-b"] = emptySeatFloor
	result, err = svc.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-b", "seat-empty")
	if err != nil || len(result.UnavailableSources) != 0 || len(result.Demos) != 0 {
		t.Fatalf("empty seat showcase = %#v err=%v, want empty result", result, err)
	}

	if _, err := svc.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-a", "rack-1"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("non-seat showcase error = %v, want not found", err)
	}

	repo.floors["floor-c"] = func() Floor {
		f := officeFloor("floor-c")
		f.Placements = []Placement{seatPlacement("seat-1", "user-gone")}
		return f
	}()
	result, err = svc.Showcase(ctx, testPrincipal("viewer"), testAccess(), "floor-c", "seat-1")
	if err != nil || len(result.Skills) != 0 || len(result.Demos) != 0 || len(result.UnavailableSources) != 0 {
		t.Fatalf("inactive occupant showcase = %#v err=%v, want empty", result, err)
	}
}

func TestShowcaseSourceTimeoutReturnsOtherSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := newFakeRepo()
		floor := officeFloor("office-a")
		floor.Placements = []Placement{seatPlacement("seat-1", "user-1")}
		repo.floors[floor.ID] = floor
		repo.people["user-1"] = Person{UserID: "user-1"}
		demos := []Demo{{ID: "demo-1", Title: "Demo", AccessURL: "/apps/demo-1"}}
		svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView}, nil,
			fakeKnowledge{waitForDeadline: true}, fakeDemos{demos: demos, delay: time.Second}, nil)

		start := time.Now()
		result, err := svc.Showcase(t.Context(), testPrincipal("viewer"), testAccess(), floor.ID, "seat-1")
		if err != nil || !slices.Equal(result.Demos, demos) || !slices.Equal(result.UnavailableSources, []ShowcaseSource{ShowcaseSourceAssistantMesh}) {
			t.Fatalf("showcase = %#v err=%v, want demo and Mesh unavailable", result, err)
		}
		if elapsed := time.Since(start); elapsed != 2*time.Second {
			t.Fatalf("showcase took %v, want both sources resolved within the Mesh deadline", elapsed)
		}
	})
}

func containsSource(sources []ShowcaseSource, want ShowcaseSource) bool {
	for _, source := range sources {
		if source == want {
			return true
		}
	}
	return false
}

func TestSearchPeopleRequiresManageAndBoundsQuery(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	repo.people["user-1"] = Person{UserID: "user-1", DisplayName: "Alice"}
	repo.people["user-2"] = Person{UserID: "user-2", DisplayName: "Bob"}

	manager := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	people, err := manager.SearchPeople(ctx, testPrincipal("mgr"), testAccess(), "ali")
	if err != nil {
		t.Fatalf("search people: %v", err)
	}
	if len(people) != 1 || people[0].UserID != "user-1" || repo.searchLimit != searchResultLimit {
		t.Fatalf("people = %#v limit=%d, want user-1 with limit %d", people, repo.searchLimit, searchResultLimit)
	}
	if _, err := manager.SearchPeople(ctx, testPrincipal("mgr"), testAccess(), strings.Repeat("a", 101)); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("long query error = %v, want invalid argument", err)
	}

	viewer := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView}, nil, nil, nil, nil)
	if _, err := viewer.SearchPeople(ctx, testPrincipal("viewer"), testAccess(), "ali"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("viewer search error = %v, want access denied", err)
	}
}

func TestActivityWindowAndUnknownEvidence(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	repo := newFakeRepo()
	repo.people["user-1"] = Person{UserID: "user-1", DisplayName: "Recent"}
	repo.people["user-2"] = Person{UserID: "user-2", DisplayName: "Old"}
	repo.people["user-3"] = Person{UserID: "user-3", DisplayName: "Absent"}
	repo.people["user-4"] = Person{UserID: "user-4", DisplayName: "Future"}
	repo.activity["user-1"] = now.Add(-ActivityWindow)
	repo.activity["user-2"] = now.Add(-ActivityWindow - time.Second)
	repo.activity["user-4"] = now.Add(time.Second)
	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView, appaccess.PermSpaceMapLayoutsManage}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }

	people, err := svc.SearchPeople(ctx, testPrincipal("mgr"), testAccess(), "")
	if err != nil {
		t.Fatalf("search people: %v", err)
	}
	activity := map[string]ActivityState{}
	for _, person := range people {
		activity[person.UserID] = person.Activity
	}
	if activity["user-1"] != ActivityActive || activity["user-2"] != ActivityInactive || activity["user-3"] != ActivityInactive || activity["user-4"] != ActivityInactive {
		t.Fatalf("activity = %#v, want boundary active and old, absent, and future inactive", activity)
	}

	repo.activityErr = errors.New("query failed")
	people, err = svc.SearchPeople(ctx, testPrincipal("mgr"), testAccess(), "")
	if err != nil {
		t.Fatalf("search people with activity failure: %v", err)
	}
	for _, person := range people {
		if person.Activity != ActivityUnknown {
			t.Fatalf("activity = %q, want unknown when evidence query fails", person.Activity)
		}
	}
}

func TestRecordActivityUsesThrottledSignal(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	repo := newFakeRepo()
	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView}, nil, nil, nil, nil)
	svc.now = func() time.Time { return now }
	if err := svc.RecordActivity(ctx, testPrincipal("user-1"), testAccess()); err != nil {
		t.Fatalf("record activity: %v", err)
	}
	if _, ok := repo.touched["user-1"]; !ok || !repo.touched["user-1"].Equal(now) || repo.touchGap != activityTouchGap {
		t.Fatalf("touched = %#v gap=%v, want user-1 at now with gap %v", repo.touched, repo.touchGap, activityTouchGap)
	}
	if err := svc.RecordActivity(ctx, domainidentity.Principal{}, testAccess()); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("empty principal activity error = %v, want unauthorized", err)
	}
}

func TestLocateResourceHidesUnboundOrRestricted(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	repo.floors["floor-a"] = officeFloor("floor-a")
	repo.floors["room-a"] = machineRoomFloor("room-a")
	repo.location["docker_host:host-1"] = ResourceLocation{FloorID: "floor-a", PlacementID: "server-1"}
	repo.location["docker_host:host-room"] = ResourceLocation{FloorID: "room-a", PlacementID: "server-room"}
	repo.location["nas_binding:nas-1"] = ResourceLocation{FloorID: "floor-a", PlacementID: "switch-1"}
	resources := fakeResources{visible: map[string]bool{"docker_host:host-1": true, "docker_host:host-room": true, "nas_binding:nas-1": false}}
	svc := newServiceForTest(repo, []string{appaccess.PermIdentityPortalView}, resources, nil, nil, nil)
	principal := testPrincipal("viewer")

	location, err := svc.LocateResource(ctx, principal, testAccess(), ResourceKindDockerHost, "host-1")
	if err != nil || location.FloorID != "floor-a" || location.PlacementID != "server-1" {
		t.Fatalf("locate visible resource = %#v err=%v", location, err)
	}
	if _, err := svc.LocateResource(ctx, principal, testAccess(), ResourceKindNASBinding, "nas-1"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("inaccessible resource error = %v, want not found", err)
	}
	if _, err := svc.LocateResource(ctx, principal, testAccess(), ResourceKindDockerHost, "unmapped"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("unmapped resource error = %v, want not found", err)
	}
	if _, err := svc.LocateResource(ctx, principal, testAccess(), ResourceKindDockerHost, "host-room"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("machine room resource error = %v, want not found", err)
	}
	if _, err := svc.LocateResource(ctx, principal, testAccess(), ResourceKind("wifi"), "host-1"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("unknown resource kind error = %v, want not found", err)
	}
}
