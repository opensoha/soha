package sohacli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func hostAdminSubcommandSpecs() []commandSpec {
	return []commandSpec{
		{
			Name:    "settings",
			Usage:   "soha host settings <get|set|rotate-gateway-token> [options]",
			Summary: "Inspect or update workspace App Hosting settings, or rotate the gateway verification token",
			Subcommands: []commandSpec{
				{Name: "get", Usage: "soha host settings get [--profile NAME] [--output json|yaml]", Summary: "Read workspace App Hosting settings"},
				{Name: "set", Usage: "soha host settings set --input FILE|-|--input-json JSON [--yes] [--profile NAME] [--output json|yaml]", Summary: "Update workspace App Hosting settings"},
				{Name: "rotate-gateway-token", Usage: "soha host settings rotate-gateway-token [--yes] [--profile NAME] [--output json|yaml]", Summary: "Rotate the App Hosting gateway token"},
			},
		},
		{
			Name:    "approvals",
			Usage:   "soha host approvals <list|approve|reject> [approval-id] [options]",
			Summary: "Review and decide hosted application organization-visibility approval requests",
			Subcommands: []commandSpec{
				{Name: "list", Usage: "soha host approvals list [--status STATUS] [--limit N] [--offset N] [--profile NAME] [--output json|yaml]", Summary: "List pending or historical visibility approval requests"},
				{Name: "approve", Usage: "soha host approvals approve <approval-id> [--reason TEXT] [--yes] [--profile NAME] [--output json|yaml]", Summary: "Approve a hosted application visibility request"},
				{Name: "reject", Usage: "soha host approvals reject <approval-id> [--reason TEXT] [--yes] [--profile NAME] [--output json|yaml]", Summary: "Reject a hosted application visibility request"},
			},
		},
		{
			Name:    "suspend",
			Usage:   "soha host suspend <app-id> [--reason TEXT] [--yes] [--profile NAME] [--output json|yaml]",
			Summary: "Suspend a hosted application as an administrator and revoke visitor routing",
		},
		{
			Name:    "unsuspend",
			Usage:   "soha host unsuspend <app-id> [--reason TEXT] [--yes] [--profile NAME] [--output json|yaml]",
			Summary: "Lift administrative suspension on a hosted application",
		},
		{
			Name:    "transfer",
			Usage:   "soha host transfer <app-id> --new-owner-user-id <user-id> [--reason TEXT] [--yes] [--profile NAME] [--output json|yaml]",
			Summary: "Transfer hosted application ownership to another workspace user",
		},
		{
			Name:    "logs",
			Usage:   "soha host logs <app-id> --revision <revision-id> [--tail N] [--profile NAME] [--output json|yaml]",
			Summary: "Read build or runtime logs for a hosted application revision",
		},
		{
			Name:    "runtime-usage",
			Usage:   "soha host runtime-usage <app-id> [--profile NAME] [--output json|yaml]",
			Summary: "Inspect dynamic runtime resource usage for a hosted application",
		},
		{
			Name:    "portal",
			Usage:   "soha host portal list [--query TEXT] [--limit N] [--offset N] [--profile NAME] [--output json|yaml]",
			Summary: "List hosted applications visible in the colleague portal catalog",
			Subcommands: []commandSpec{
				{Name: "list", Usage: "soha host portal list [--query TEXT] [--limit N] [--offset N] [--profile NAME] [--output json|yaml]", Summary: "List published portal hosted applications"},
			},
		},
	}
}

func runHostSettings(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "host settings requires get, set, or rotate-gateway-token"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "get":
		return runSimpleOpsGet(ctx, "host settings get", "/api/v1/app-hosting/settings", rest, rt)
	case "set":
		return runSimpleOpsPut(ctx, "host settings set", "/api/v1/app-hosting/settings", rest, rt, "Update workspace App Hosting settings?")
	case "rotate-gateway-token":
		return runSimpleOpsPost(ctx, "host settings rotate-gateway-token", "/api/v1/app-hosting/settings/gateway-token/rotate", rest, rt, false, false, "Rotate App Hosting gateway token?")
	default:
		return usageError{message: fmt.Sprintf("unknown host settings command %q; expected get, set, or rotate-gateway-token", action)}
	}
}

func runHostApprovals(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "host approvals requires list, approve, or reject"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		fs := newRuntimeFlagSet("host approvals list", rest, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, false, false)
		status := fs.String("status", "", "filter by approval status")
		limit := fs.Int("limit", 50, "maximum items (1..200)")
		offset := fs.Int("offset", 0, "pagination offset")
		positionals, err := parseHostInterspersedFlags(fs, rest)
		if err != nil {
			return err
		}
		if len(positionals) != 0 {
			return usageError{message: "host approvals list does not accept positional arguments"}
		}
		q := url.Values{}
		if err := setBoundedLimitQuery(q, *limit, 1, 200); err != nil {
			return err
		}
		if *offset < 0 {
			return usageError{message: "--offset must be >= 0"}
		}
		if *offset > 0 {
			q.Set("offset", strconv.Itoa(*offset))
		}
		if v := strings.TrimSpace(*status); v != "" {
			q.Set("status", v)
		}
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: appendOpsQuery("/api/v1/app-hosting/approvals", q), flags: opt})
	case "approve", "reject":
		fs := newRuntimeFlagSet("host approvals "+action, rest, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, false, true)
		reason := fs.String("reason", "", "decision reason")
		positionals, err := parseHostInterspersedFlags(fs, rest)
		if err != nil {
			return err
		}
		if len(positionals) != 1 {
			return usageError{message: fmt.Sprintf("host approvals %s requires one approval ID", action)}
		}
		seg, err := requireOpsSegment(positionals[0], "approval ID")
		if err != nil {
			return err
		}
		body := map[string]any{}
		if v := strings.TrimSpace(*reason); v != "" {
			body["reason"] = v
		}
		path := fmt.Sprintf("/api/v1/app-hosting/approvals/%s/%s", seg, action)
		prompt := fmt.Sprintf("%s App Hosting approval %s?", strings.ToUpper(action[:1])+action[1:], terminalLabel(positionals[0]))
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, body: body, confirmPrompt: prompt})
	default:
		return usageError{message: fmt.Sprintf("unknown host approvals command %q; expected list, approve, or reject", action)}
	}
}

func runHostSuspendLifecycle(ctx context.Context, action string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("host "+action, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, true)
	reason := fs.String("reason", "", "administrative reason")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("host %s requires one app ID", action)}
	}
	seg, err := requireOpsSegment(positionals[0], "app ID")
	if err != nil {
		return err
	}
	body := map[string]any{}
	if v := strings.TrimSpace(*reason); v != "" {
		body["reason"] = v
	}
	path := fmt.Sprintf("/api/v1/app-hosting/apps/%s/%s", seg, action)
	prompt := fmt.Sprintf("%s hosted app %s?", strings.ToUpper(action[:1])+action[1:], terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, body: body, confirmPrompt: prompt})
}

func runHostTransfer(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("host transfer", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, true)
	newOwner := fs.String("new-owner-user-id", "", "target owner user ID")
	reason := fs.String("reason", "", "transfer reason")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: "host transfer requires one app ID"}
	}
	if strings.TrimSpace(*newOwner) == "" {
		return usageError{message: "host transfer requires --new-owner-user-id"}
	}
	seg, err := requireOpsSegment(positionals[0], "app ID")
	if err != nil {
		return err
	}
	body := map[string]any{"newOwnerUserId": strings.TrimSpace(*newOwner)}
	if v := strings.TrimSpace(*reason); v != "" {
		body["reason"] = v
	}
	path := fmt.Sprintf("/api/v1/app-hosting/apps/%s/transfer", seg)
	prompt := fmt.Sprintf("Transfer hosted app %s to %s?", terminalLabel(positionals[0]), terminalLabel(*newOwner))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, body: body, confirmPrompt: prompt})
}

func runHostRevisionLogs(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("host logs", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	revision := fs.String("revision", "", "revision ID")
	tail := fs.Int("tail", 0, "optional tail line count")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: "host logs requires one app ID"}
	}
	appSeg, err := requireOpsSegment(positionals[0], "app ID")
	if err != nil {
		return err
	}
	revSeg, err := requireOpsSegment(*revision, "--revision")
	if err != nil {
		return err
	}
	q := url.Values{}
	if *tail > 0 {
		q.Set("tail", strconv.Itoa(*tail))
	}
	path := appendOpsQuery(fmt.Sprintf("/api/v1/app-hosting/apps/%s/revisions/%s/logs", appSeg, revSeg), q)
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
}

func runHostRuntimeUsage(ctx context.Context, args []string, rt Runtime) error {
	return runNamedOpsGet(ctx, "host runtime-usage", "/api/v1/app-hosting/apps/%s/runtime-usage", "app ID", args, rt)
}

func runHostPortal(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 || args[0] != "list" {
		return usageError{message: "host portal requires list"}
	}
	fs := newRuntimeFlagSet("host portal list", args[1:], rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	queryText := fs.String("query", "", "search query")
	limit := fs.Int("limit", 50, "maximum items (1..200)")
	offset := fs.Int("offset", 0, "pagination offset")
	positionals, err := parseHostInterspersedFlags(fs, args[1:])
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "host portal list does not accept positional arguments"}
	}
	q := url.Values{}
	if err := setBoundedLimitQuery(q, *limit, 1, 200); err != nil {
		return err
	}
	if *offset < 0 {
		return usageError{message: "--offset must be >= 0"}
	}
	if *offset > 0 {
		q.Set("offset", strconv.Itoa(*offset))
	}
	if v := strings.TrimSpace(*queryText); v != "" {
		q.Set("query", v)
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: appendOpsQuery("/api/v1/app-hosting/portal/apps", q), flags: opt})
}
