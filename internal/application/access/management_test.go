package access

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	userrepo "github.com/opensoha/soha/internal/repository/user"
)

type stubUserManager struct{}

func (stubUserManager) GetByID(context.Context, string) (userrepo.User, error) {
	return userrepo.User{ID: "user-1"}, nil
}
func (stubUserManager) CreateUser(context.Context, domainaccess.UserInput) (domainaccess.UserRecord, error) {
	return domainaccess.UserRecord{}, nil
}
func (stubUserManager) UpdateUser(context.Context, string, domainaccess.UserInput) (domainaccess.UserRecord, error) {
	return domainaccess.UserRecord{}, nil
}
func (stubUserManager) DeleteUser(context.Context, string) error                    { return nil }
func (stubUserManager) RevokeSessionsByUserID(context.Context, string) error        { return nil }
func (stubUserManager) ReplaceRoleBindings(context.Context, string, []string) error { return nil }
func (stubUserManager) ReplaceTeamBindings(context.Context, string, []string) error { return nil }
func (stubUserManager) CreateTeam(context.Context, domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	return domainaccess.TeamRecord{}, nil
}
func (stubUserManager) UpdateTeam(context.Context, string, domainaccess.TeamInput) (domainaccess.TeamRecord, error) {
	return domainaccess.TeamRecord{}, nil
}
func (stubUserManager) DeleteTeam(context.Context, string) error { return nil }

type captureUserManager struct {
	stubUserManager
	lastCreateUserInput domainaccess.UserInput
}

func (s *captureUserManager) CreateUser(_ context.Context, input domainaccess.UserInput) (domainaccess.UserRecord, error) {
	s.lastCreateUserInput = input
	return domainaccess.UserRecord{
		ID:          input.ID,
		Username:    input.Username,
		Email:       input.Email,
		DisplayName: input.DisplayName,
		Status:      input.Status,
		Roles:       input.RoleIDs,
		Teams:       input.TeamIDs,
	}, nil
}

type capturePolicyManager struct {
	lastRoleInput domainaccess.RoleInput
}

func (s *capturePolicyManager) CreateRole(_ context.Context, input domainaccess.RoleInput) (domainaccess.RoleRecord, error) {
	s.lastRoleInput = input
	return domainaccess.RoleRecord{
		ID:             input.ID,
		Name:           input.Name,
		Scope:          input.Scope,
		PermissionKeys: input.PermissionKeys,
	}, nil
}
func (s *capturePolicyManager) UpdateRole(_ context.Context, _ string, input domainaccess.RoleInput) (domainaccess.RoleRecord, error) {
	s.lastRoleInput = input
	return domainaccess.RoleRecord{
		ID:             input.ID,
		Name:           input.Name,
		Scope:          input.Scope,
		PermissionKeys: input.PermissionKeys,
	}, nil
}
func (s *capturePolicyManager) DeleteRole(context.Context, string) error { return nil }
func (s *capturePolicyManager) CreatePolicy(context.Context, domainaccess.PolicyInput) (domainaccess.Policy, error) {
	return domainaccess.Policy{}, nil
}
func (s *capturePolicyManager) UpdatePolicy(context.Context, string, domainaccess.PolicyInput) (domainaccess.Policy, error) {
	return domainaccess.Policy{}, nil
}
func (s *capturePolicyManager) DeletePolicy(context.Context, string) error { return nil }

func TestManagementCreateRoleRequiresExplicitManagePermission(t *testing.T) {
	service := NewManagement(stubUserManager{}, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"delegated": {PermAccessRolesView},
		},
	}), nil, nil)

	_, err := service.CreateRole(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainaccess.RoleInput{
		Name: "Custom Role",
	})
	if err == nil {
		t.Fatalf("CreateRole error = nil, want access denied")
	}
}

func TestManagementCreateRolePersistsNormalizedPermissionKeys(t *testing.T) {
	SetRolePermissionMatrix(nil)
	policies := &capturePolicyManager{}
	service := NewManagement(stubUserManager{}, policies, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"delegated": {ManagedActionPermission(PermAccessRolesManage, "create")},
		},
	}), nil, nil)

	item, err := service.CreateRole(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainaccess.RoleInput{
		Name: "Custom Role",
		PermissionKeys: []string{
			" access.users.view ",
			PermAccessUsersView,
			ManagedActionPermission(PermAccessScopeGrantsManage, "create"),
			ManagedActionPermission(PermAccessScopeGrantsManage, "update"),
			ManagedActionPermission(PermAccessScopeGrantsManage, "delete"),
		},
	})
	if err != nil {
		t.Fatalf("CreateRole returned error: %v", err)
	}
	if len(policies.lastRoleInput.PermissionKeys) != 4 {
		t.Fatalf("PermissionKeys = %v, want active exact keys", policies.lastRoleInput.PermissionKeys)
	}
	for _, key := range policies.lastRoleInput.PermissionKeys {
		if !IsActiveAssignablePermission(key) {
			t.Fatalf("persisted non-assignable permission key %q", key)
		}
	}
	if !HasPermission([]string{item.ID}, ManagedActionPermission(PermAccessScopeGrantsManage, "create")) {
		t.Fatalf("runtime permission matrix not updated for created role")
	}
}

func TestManagementCreateRoleRejectsUnknownPermissionKey(t *testing.T) {
	service := NewManagement(stubUserManager{}, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{"delegated": {ManagedActionPermission(PermAccessRolesManage, "create")}},
	}), nil, nil)

	_, err := service.CreateRole(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainaccess.RoleInput{
		Name:           "Custom Role",
		PermissionKeys: []string{"unknown.resource.action"},
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CreateRole error = %v, want invalid argument", err)
	}
}

func TestManagementCreateRoleFailsClosedWithoutRuntimeResolver(t *testing.T) {
	service := NewManagement(stubUserManager{}, &capturePolicyManager{}, nil, nil, nil)

	_, err := service.CreateRole(context.Background(), domainidentity.Principal{Roles: []string{"admin"}}, domainaccess.RoleInput{
		Name: "Custom Role",
	})
	if err == nil {
		t.Fatalf("CreateRole error = nil, want runtime resolver failure")
	}
}

func TestManagementCreateUserGeneratesUUIDWhenIDMissing(t *testing.T) {
	SetRolePermissionMatrix(nil)
	users := &captureUserManager{}
	service := NewManagement(users, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"delegated": {ManagedActionPermission(PermAccessUsersManage, "create")},
		},
	}), nil, nil)

	item, err := service.CreateUser(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainaccess.UserInput{
		Username:    " opensoha ",
		Email:       " opensoha@soha.local ",
		DisplayName: " OpenSoha ",
	})
	if err != nil {
		t.Fatalf("CreateUser returned error: %v", err)
	}
	if users.lastCreateUserInput.ID == "" {
		t.Fatalf("CreateUser input ID = empty, want generated UUID")
	}
	if users.lastCreateUserInput.ID == "opensoha" {
		t.Fatalf("CreateUser input ID = opensoha, want generated UUID")
	}
	if _, err := uuid.Parse(users.lastCreateUserInput.ID); err != nil {
		t.Fatalf("CreateUser input ID should be a UUID: %v", err)
	}
	if item.ID != users.lastCreateUserInput.ID {
		t.Fatalf("CreateUser item ID = %q, want %q", item.ID, users.lastCreateUserInput.ID)
	}
	if users.lastCreateUserInput.Username != "opensoha" {
		t.Fatalf("CreateUser username = %q, want trimmed username", users.lastCreateUserInput.Username)
	}
}

func TestManagementCreateUserRejectsNonUUIDID(t *testing.T) {
	SetRolePermissionMatrix(nil)
	users := &captureUserManager{}
	service := NewManagement(users, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"delegated": {ManagedActionPermission(PermAccessUsersManage, "create")},
		},
	}), nil, nil)

	_, err := service.CreateUser(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, domainaccess.UserInput{
		ID:       "opensoha",
		Username: "opensoha",
		Email:    "opensoha@soha.local",
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CreateUser error = %v, want invalid argument", err)
	}
	if users.lastCreateUserInput.ID != "" {
		t.Fatalf("CreateUser reached repository with ID %q", users.lastCreateUserInput.ID)
	}
}

func TestManagementUserWritesRequireBindingPermissions(t *testing.T) {
	principal := domainidentity.Principal{Roles: []string{"delegated"}}
	validInput := domainaccess.UserInput{
		Username: "opensoha",
		Email:    "opensoha@soha.local",
	}

	t.Run("create with roles", func(t *testing.T) {
		service := NewManagement(stubUserManager{}, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
			matrix: map[string][]string{"delegated": {ManagedActionPermission(PermAccessUsersManage, "create")}},
		}), nil, nil)
		input := validInput
		input.RoleIDs = []string{"readonly"}
		if _, err := service.CreateUser(context.Background(), principal, input); err == nil {
			t.Fatal("CreateUser error = nil, want replace-roles permission denial")
		}
	})

	t.Run("update with teams", func(t *testing.T) {
		service := NewManagement(stubUserManager{}, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
			matrix: map[string][]string{"delegated": {ManagedActionPermission(PermAccessUsersManage, "update")}},
		}), nil, nil)
		input := validInput
		input.TeamIDs = []string{"platform"}
		if _, err := service.UpdateUser(context.Background(), principal, "user-1", input); err == nil {
			t.Fatal("UpdateUser error = nil, want replace-teams permission denial")
		}
	})
}

func TestNormalizeWriteErrorPreservesNotFound(t *testing.T) {
	err := normalizeWriteError(userrepo.ErrNotFound)
	if err == nil {
		t.Fatalf("normalizeWriteError = nil, want not found error")
	}
	if errors.Is(err, userrepo.ErrNotFound) {
		t.Fatalf("normalizeWriteError should wrap repository not found into app error")
	}
}

type deleteBackchannelUserManager struct {
	stubUserManager
	deleteErr error
	events    *[]string
}

func (m *deleteBackchannelUserManager) DeleteUser(_ context.Context, _ string) error {
	*m.events = append(*m.events, "delete")
	return m.deleteErr
}

func TestManagementServiceDeleteUserDispatchesBackchannelAfterCommit(t *testing.T) {
	t.Run("success dispatches after delete", func(t *testing.T) {
		events := []string{}
		users := &deleteBackchannelUserManager{events: &events}
		service := NewManagement(users, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
			matrix: map[string][]string{"delegated": {ManagedActionPermission(PermAccessUsersManage, "delete")}},
		}), nil, nil)
		service.SetUserDeletionBackchannelHook(func(_ context.Context, userID string) func(context.Context) {
			events = append(events, "snapshot:"+userID)
			return func(_ context.Context) {
				events = append(events, "dispatch:"+userID)
			}
		})

		if err := service.DeleteUser(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, "user-1"); err != nil {
			t.Fatalf("DeleteUser failed: %v", err)
		}
		want := []string{"snapshot:user-1", "delete", "dispatch:user-1"}
		if len(events) != len(want) || events[0] != want[0] || events[1] != want[1] || events[2] != want[2] {
			t.Fatalf("events = %v, want %v", events, want)
		}
	})

	t.Run("failed delete does not dispatch", func(t *testing.T) {
		events := []string{}
		users := &deleteBackchannelUserManager{events: &events, deleteErr: errors.New("boom")}
		service := NewManagement(users, &capturePolicyManager{}, NewPermissionResolver(stubRolePermissionReader{
			matrix: map[string][]string{"delegated": {ManagedActionPermission(PermAccessUsersManage, "delete")}},
		}), nil, nil)
		service.SetUserDeletionBackchannelHook(func(_ context.Context, userID string) func(context.Context) {
			events = append(events, "snapshot:"+userID)
			return func(_ context.Context) {
				events = append(events, "dispatch:"+userID)
			}
		})

		if err := service.DeleteUser(context.Background(), domainidentity.Principal{Roles: []string{"delegated"}}, "user-1"); err == nil {
			t.Fatal("expected DeleteUser error")
		}
		if len(events) != 2 || events[0] != "snapshot:user-1" || events[1] != "delete" {
			t.Fatalf("events = %v, want snapshot and delete only", events)
		}
	})
}
