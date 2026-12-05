package sohacli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func runObserveOnCall(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "observe oncall requires schedules, rotations, escalation-policies, assignment-rules, current, resolve, or tasks"}
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "schedules":
		return runOnCallCollection(ctx, "observe oncall schedules", "/api/v1/oncall/schedules", "schedule ID", rest, rt)
	case "rotations":
		return runOnCallCollection(ctx, "observe oncall rotations", "/api/v1/oncall/rotations", "rotation ID", rest, rt)
	case "escalation-policies":
		return runOnCallCollection(ctx, "observe oncall escalation-policies", "/api/v1/oncall/escalation-policies", "escalation policy ID", rest, rt)
	case "assignment-rules":
		return runOnCallCollection(ctx, "observe oncall assignment-rules", "/api/v1/oncall/assignment-rules", "assignment rule ID", rest, rt)
	case "current":
		return runObserveOnCallCurrent(ctx, rest, rt)
	case "resolve":
		return runObserveOnCallResolve(ctx, rest, rt)
	case "tasks":
		return runObserveOnCallTasks(ctx, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown observe oncall command %q", sub)}
	}
}

func runOnCallCollection(ctx context.Context, name, basePath, idLabel string, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: name + " requires list, create, or update"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, name+" list", basePath, rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, name+" create", basePath, rest, rt, true, false, fmt.Sprintf("Run %s create?", name))
	case "update":
		return runNamedOpsPut(ctx, name+" update", basePath+"/%s", idLabel, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("%s supports list, create, or update", name)}
	}
}

func runObserveOnCallCurrent(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("observe oncall current", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	ref := fs.String("ref", "", "schedule ID or escalation policy reference")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "observe oncall current does not accept positional arguments"}
	}
	trimmedRef := strings.TrimSpace(*ref)
	if trimmedRef == "" {
		return usageError{message: "observe oncall current requires --ref"}
	}
	query := url.Values{"ref": {trimmedRef}}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method: http.MethodGet,
		path:   appendOpsQuery("/api/v1/oncall/current", query),
		flags:  opt,
	})
}

func runObserveOnCallResolve(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("observe oncall resolve", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	alertID := fs.String("alert-id", "", "alert event ID")
	alertCategory := fs.String("alert-category", "", "alert category")
	alertName := fs.String("alert-name", "", "alert name")
	integrationID := fs.String("integration-id", "", "alert integration ID")
	integrationType := fs.String("integration-type", "", "alert integration type")
	businessLineID := fs.String("business-line-id", "", "business line ID")
	role := fs.String("role", "", "target responder role")
	severity := fs.String("severity", "", "alert severity")
	service := fs.String("service", "", "service name")
	clusterID := fs.String("cluster-id", "", "cluster ID")
	namespace := fs.String("namespace", "", "namespace")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "observe oncall resolve does not accept positional arguments"}
	}
	query := url.Values{}
	for key, val := range map[string]string{
		"alertId":         *alertID,
		"alertCategory":   *alertCategory,
		"alertName":       *alertName,
		"integrationId":   *integrationID,
		"integrationType": *integrationType,
		"businessLineId":  *businessLineID,
		"role":            *role,
		"severity":        *severity,
		"service":         *service,
		"clusterId":       *clusterID,
		"namespace":       *namespace,
	} {
		if trimmed := strings.TrimSpace(val); trimmed != "" {
			query.Set(key, trimmed)
		}
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method: http.MethodGet,
		path:   appendOpsQuery("/api/v1/oncall/resolve", query),
		flags:  opt,
	})
}

func runObserveOnCallTasks(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("observe oncall tasks", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	limit := fs.Int("limit", 50, "maximum on-call tasks, from 1 to 200")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "observe oncall tasks does not accept positional arguments"}
	}
	query := url.Values{}
	if err := setBoundedLimitQuery(query, *limit, 1, 200); err != nil {
		return err
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method: http.MethodGet,
		path:   appendOpsQuery("/api/v1/oncall/tasks", query),
		flags:  opt,
	})
}
