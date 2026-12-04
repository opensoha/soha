package sohacli

import (
	"context"
	"fmt"
)

func accessCommandSpec() commandSpec {
	return commandSpec{
		Name:    "access",
		Usage:   "soha access <users|roles|teams|policies|permissions|snapshot> [action] [options]",
		Summary: "Inspect users, roles, teams, access policies, and effective permissions (read-only)",
		Handler: runAccess,
		Subcommands: []commandSpec{
			catalogSpec("users", "soha access users list [options]", "List authorized access users", "list"),
			catalogSpec("roles", "soha access roles <list|get> [ROLE_ID] [options]", "List roles or inspect one role by ID", "list", "get"),
			catalogSpec("teams", "soha access teams list [options]", "List authorized access teams", "list"),
			catalogSpec("policies", "soha access policies list [options]", "List authorized access policies", "list"),
			catalogSpec("permissions", "soha access permissions [options]", "Read the active permission catalog"),
			catalogSpec("snapshot", "soha access snapshot [options]", "Read the effective permission snapshot for the current principal"),
		},
	}
}

func runAccess(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "access requires users, roles, teams, policies, permissions, or snapshot"}
	}
	resource, rest := args[0], args[1:]
	switch resource {
	case "users":
		return runAccessListOnly(ctx, "access users", "/api/v1/access/users", rest, rt)
	case "roles":
		return runAccessRoles(ctx, rest, rt)
	case "teams":
		return runAccessListOnly(ctx, "access teams", "/api/v1/access/teams", rest, rt)
	case "policies":
		return runAccessListOnly(ctx, "access policies", "/api/v1/access/policies", rest, rt)
	case "permissions":
		return runSimpleOpsGet(ctx, "access permissions", "/api/v1/access/permissions", rest, rt)
	case "snapshot":
		return runSimpleOpsGet(ctx, "access snapshot", "/api/v1/access/permission-snapshot", rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown access resource %q", resource)}
	}
}

func runAccessListOnly(ctx context.Context, name, path string, args []string, rt Runtime) error {
	if len(args) == 0 || args[0] != "list" {
		return usageError{message: name + " supports list"}
	}
	return runSimpleOpsGet(ctx, name+" list", path, args[1:], rt)
}

func runAccessRoles(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "access roles requires list or get"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "access roles list", "/api/v1/access/roles", rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "access roles get", "/api/v1/access/roles/%s", "role ID", rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown access roles action %q", action)}
	}
}
