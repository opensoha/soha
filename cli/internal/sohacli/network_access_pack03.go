package sohacli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func runNetworkAccessPack03(ctx context.Context, resource string, args []string, rt Runtime) error {
	switch resource {
	case "vpn":
		return runNetworkAccessVPN(ctx, args, rt)
	case "onboarding":
		return runNetworkAccessOnboarding(ctx, args, rt)
	case "response":
		return runNetworkAccessResponse(ctx, args, rt)
	case "proxy-instances":
		return runNetworkAccessProxyInstances(ctx, args, rt)
	default:
		return usageError{message: "unsupported network-access resource"}
	}
}

func runNetworkAccessVPN(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access vpn requires dashboard, profiles, selection-policies, selection-preview, current-connection, connection-options, revoke-session, or release-revocation"}
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "dashboard", "current-connection", "connection-options":
		return runSimpleOpsGet(ctx, "network-access vpn "+sub, "/api/v1/network-access/vpn/"+sub, rest, rt)
	case "selection-preview":
		return runSimpleOpsPost(ctx, "network-access vpn selection-preview", "/api/v1/network-access/vpn/selection-preview", rest, rt, true, true, "")
	case "revoke-session":
		return runNamedOpsAction(ctx, "network-access vpn revoke-session", "/api/v1/network-access/sessions/%s/vpn-revocation", "session ID", rest, rt, true)
	case "release-revocation":
		return runNamedOpsAction(ctx, "network-access vpn release-revocation", "/api/v1/network-access/sessions/%s/vpn-revocation/release", "session ID", rest, rt, true)
	case "profiles":
		return runVersionedResourceOps(ctx, "network-access vpn profiles", "/api/v1/network-access/vpn/profiles", rest, rt, false)
	case "selection-policies":
		return runVersionedResourceOps(ctx, "network-access vpn selection-policies", "/api/v1/network-access/vpn/selection-policies", rest, rt, false)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access vpn command %q", sub)}
	}
}

func runNetworkAccessOnboarding(ctx context.Context, args []string, rt Runtime) error {
	if len(args) < 2 {
		return usageError{message: "network-access onboarding requires policy <get|set>, devices <list|remove>, requests <create|get>, or admin-requests <list|approve|reject|revoke|unblock>"}
	}
	const base = "/api/v1/network-access/endpoint-onboarding"
	group, action, rest := args[0], args[1], args[2:]
	switch group {
	case "policy":
		if action == "get" {
			return runSimpleOpsGet(ctx, "network-access onboarding policy get", base+"/policy", rest, rt)
		}
		if action == "set" {
			return runSimpleOpsPut(ctx, "network-access onboarding policy set", base+"/policy", rest, rt, "Update endpoint onboarding policy?")
		}
		return usageError{message: "network-access onboarding policy supports get or set"}
	case "devices":
		if action == "list" {
			return runSimpleOpsGet(ctx, "network-access onboarding devices list", base+"/devices", rest, rt)
		}
		if action == "remove" {
			return runNamedOpsAction(ctx, "network-access onboarding devices remove", base+"/devices/%s/remove", "request ID", rest, rt, true)
		}
		return usageError{message: "network-access onboarding devices supports list or remove"}
	case "requests":
		if action == "create" {
			return runSimpleOpsPost(ctx, "network-access onboarding requests create", base+"/requests", rest, rt, true, false, "Create endpoint onboarding request?")
		}
		if action == "get" {
			return runNamedOpsGet(ctx, "network-access onboarding requests get", base+"/requests/%s", "request ID", rest, rt)
		}
		return usageError{message: "network-access onboarding requests supports create or get"}
	case "admin-requests":
		if action == "list" {
			return runSimpleOpsGet(ctx, "network-access onboarding admin-requests list", base+"/admin/requests", rest, rt)
		}
		switch action {
		case "approve", "reject", "revoke", "unblock":
			return runNamedOpsAction(ctx, "network-access onboarding admin-requests "+action, base+"/admin/requests/%s/"+action, "request ID", rest, rt, true)
		default:
			return usageError{message: "network-access onboarding admin-requests supports list, approve, reject, revoke, or unblock"}
		}
	default:
		return usageError{message: fmt.Sprintf("unknown network-access onboarding group %q", group)}
	}
}

func runNetworkAccessResponse(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access response requires policies, events, presence, or maintenance-windows"}
	}
	group, rest := args[0], args[1:]
	switch group {
	case "policies":
		return runVersionedResourceOps(ctx, "network-access response policies", "/api/v1/network-access/endpoint-response-policies", rest, rt, true)
	case "events":
		return runNetworkAccessResponseEvents(ctx, rest, rt)
	case "presence":
		return runNamedOpsGet(ctx, "network-access response presence", "/api/v1/network-access/endpoint-devices/%s/presence", "device ID", rest, rt)
	case "maintenance-windows":
		return runNetworkAccessMaintenanceWindows(ctx, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access response group %q", group)}
	}
}

func runNetworkAccessResponseEvents(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access response events requires list, get, or restore"}
	}
	action, rest := args[0], args[1:]
	const base = "/api/v1/network-access/endpoint-response-events"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access response events list", base, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "network-access response events get", base+"/%s", "event ID", rest, rt)
	case "restore":
		return runNamedOpsAction(ctx, "network-access response events restore", base+"/%s/restore", "event ID", rest, rt, true)
	default:
		return usageError{message: "network-access response events supports list, get, or restore"}
	}
}

func runNetworkAccessMaintenanceWindows(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access response maintenance-windows requires list, create, or delete"}
	}
	action, rest := args[0], args[1:]
	const base = "/api/v1/network-access/endpoint-maintenance-windows"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access response maintenance-windows list", base, rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, "network-access response maintenance-windows create", base, rest, rt, true, false, "Create endpoint maintenance window?")
	case "delete":
		return runNamedOpsDelete(ctx, "network-access response maintenance-windows delete", base+"/%s", "window ID", rest, rt)
	default:
		return usageError{message: "network-access response maintenance-windows supports list, create, or delete"}
	}
}

func runNetworkAccessProxyInstances(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access proxy-instances requires list, get, connections, close-connection, or commands"}
	}
	const base = "/api/v1/network-access/proxy-instances"
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access proxy-instances list", base, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "network-access proxy-instances get", base+"/%s", "instance ID", rest, rt)
	case "connections":
		return runNamedOpsGet(ctx, "network-access proxy-instances connections", base+"/%s/connections", "instance ID", rest, rt)
	case "close-connection":
		return runProxyCloseConnection(ctx, rest, rt)
	case "commands":
		return runProxyInstanceCommands(ctx, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access proxy-instances action %q", action)}
	}
}

func runProxyCloseConnection(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("network-access proxy-instances close-connection", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 2 {
		return usageError{message: "close-connection requires INSTANCE_ID and CONNECTION_ID"}
	}
	instSeg, err := requireOpsSegment(positionals[0], "instance ID")
	if err != nil {
		return err
	}
	connSeg, err := requireOpsSegment(positionals[1], "connection ID")
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/api/v1/network-access/proxy-instances/%s/connections/%s/close", instSeg, connSeg)
	prompt := fmt.Sprintf("Close proxy connection %s on instance %s?", terminalLabel(positionals[1]), terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, allowBody: true, confirmPrompt: prompt})
}

func runProxyInstanceCommands(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "proxy-instances commands requires queue, get, or cancel"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "queue":
		return runNamedOpsAction(ctx, "network-access proxy-instances commands queue", "/api/v1/network-access/proxy-instances/%s/commands", "instance ID", rest, rt, true)
	case "get", "cancel":
		fs := newRuntimeFlagSet("network-access proxy-instances commands "+action, rest, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, false, action == "cancel")
		positionals, err := parseHostInterspersedFlags(fs, rest)
		if err != nil {
			return err
		}
		if len(positionals) != 2 {
			return usageError{message: fmt.Sprintf("proxy-instances commands %s requires INSTANCE_ID and COMMAND_ID", action)}
		}
		instSeg, err := requireOpsSegment(positionals[0], "instance ID")
		if err != nil {
			return err
		}
		cmdSeg, err := requireOpsSegment(positionals[1], "command ID")
		if err != nil {
			return err
		}
		if action == "get" {
			path := fmt.Sprintf("/api/v1/network-access/proxy-instances/%s/commands/%s", instSeg, cmdSeg)
			return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
		}
		path := fmt.Sprintf("/api/v1/network-access/proxy-instances/%s/commands/%s/cancel", instSeg, cmdSeg)
		prompt := fmt.Sprintf("Cancel proxy command %s on instance %s?", terminalLabel(positionals[1]), terminalLabel(positionals[0]))
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, confirmPrompt: prompt})
	default:
		return usageError{message: "proxy-instances commands supports queue, get, or cancel"}
	}
}

func runVersionedResourceOps(ctx context.Context, name, basePath string, args []string, rt Runtime, withPreview bool) error {
	if len(args) == 0 {
		return usageError{message: name + " requires list, get, create, update, delete, publish, rollback, or revisions"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, name+" list", basePath, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, name+" get", basePath+"/%s", "resource ID", rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, name+" create", basePath, rest, rt, true, false, "Create "+name+"?")
	case "update":
		return runNamedOpsPut(ctx, name+" update", basePath+"/%s", "resource ID", rest, rt)
	case "delete":
		return runNamedOpsDelete(ctx, name+" delete", basePath+"/%s", "resource ID", rest, rt)
	case "publish":
		return runNamedOpsAction(ctx, name+" publish", basePath+"/%s/publish", "resource ID", rest, rt, true)
	case "rollback":
		return runNamedOpsAction(ctx, name+" rollback", basePath+"/%s/rollback", "resource ID", rest, rt, true)
	case "revisions":
		return runNamedOpsGet(ctx, name+" revisions", basePath+"/%s/revisions", "resource ID", rest, rt)
	case "preview":
		if !withPreview {
			return usageError{message: fmt.Sprintf("unknown %s action %q", name, action)}
		}
		return runNamedOpsReadPost(ctx, name+" preview", basePath+"/%s/preview", "resource ID", rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown %s action %q", name, action)}
	}
}

func runSimpleOpsGet(ctx context.Context, name, path string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	queryStr := fs.String("query", "", "optional search query")
	status := fs.String("status", "", "optional status filter")
	limit := fs.Int("limit", 0, "optional limit")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: name + " does not accept positional arguments"}
	}
	q := url.Values{}
	if v := strings.TrimSpace(*queryStr); v != "" {
		q.Set("query", v)
	}
	if v := strings.TrimSpace(*status); v != "" {
		q.Set("status", v)
	}
	if *limit > 0 {
		if err := setBoundedLimitQuery(q, *limit, 1, 200); err != nil {
			return err
		}
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: appendOpsQuery(path, q), flags: opt})
}

func runNamedOpsGet(ctx context.Context, name, pathFmt, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	seg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: fmt.Sprintf(pathFmt, seg), flags: opt})
}

func runSimpleOpsPost(ctx context.Context, name, path string, args []string, rt Runtime, requireBody, readOnly bool, confirmPrompt string) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, !readOnly)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: name + " does not accept positional arguments"}
	}
	if readOnly {
		confirmPrompt = ""
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method:        http.MethodPost,
		path:          path,
		flags:         opt,
		allowBody:     true,
		requireBody:   requireBody,
		confirmPrompt: confirmPrompt,
	})
}

func runSimpleOpsPut(ctx context.Context, name, path string, args []string, rt Runtime, confirmPrompt string) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: name + " does not accept positional arguments"}
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method:        http.MethodPut,
		path:          path,
		flags:         opt,
		requireBody:   true,
		confirmPrompt: confirmPrompt,
	})
}

func runNamedOpsPut(ctx context.Context, name, pathFmt, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	seg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("Run %s for %s?", name, terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPut, path: fmt.Sprintf(pathFmt, seg), flags: opt, requireBody: true, confirmPrompt: prompt})
}

func runNamedOpsDelete(ctx context.Context, name, pathFmt, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	seg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("Delete %s %s?", idLabel, terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodDelete, path: fmt.Sprintf(pathFmt, seg), flags: opt, confirmPrompt: prompt})
}

func runNamedOpsAction(ctx context.Context, name, pathFmt, idLabel string, args []string, rt Runtime, allowBody bool) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, allowBody, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	seg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("Run %s for %s?", name, terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: fmt.Sprintf(pathFmt, seg), flags: opt, allowBody: allowBody, confirmPrompt: prompt})
}

func runNamedOpsReadPost(ctx context.Context, name, pathFmt, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, false)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	seg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: fmt.Sprintf(pathFmt, seg), flags: opt, allowBody: true})
}
