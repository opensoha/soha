package sohacli

import (
	"context"
	"fmt"
	"net/http"
)

func isDeliveryApplicationOpsAction(action string) bool {
	switch action {
	case "environments", "runtime-summary", "pods", "service-directory":
		return true
	default:
		return false
	}
}

func runDeliveryApplicationOps(ctx context.Context, action string, args []string, rt Runtime) error {
	switch action {
	case "environments":
		return runNamedOpsGet(ctx, "delivery applications environments", "/api/v1/applications/%s/application-environments", "application ID", args, rt)
	case "service-directory":
		return runNamedOpsGet(ctx, "delivery applications service-directory", "/api/v1/applications/%s/service-directory", "application ID", args, rt)
	case "runtime-summary":
		fs := newRuntimeFlagSet("delivery applications runtime-summary", args, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, false, false)
		appEnvID := fs.String("application-environment-id", "", "application environment binding ID")
		positionals, err := parseHostInterspersedFlags(fs, args)
		if err != nil {
			return err
		}
		if len(positionals) != 1 {
			return usageError{message: "delivery applications runtime-summary requires one application ID"}
		}
		appSeg, err := requireOpsSegment(positionals[0], "application ID")
		if err != nil {
			return err
		}
		envSeg, err := requireOpsSegment(*appEnvID, "--application-environment-id")
		if err != nil {
			return err
		}
		path := fmt.Sprintf("/api/v1/applications/%s/application-environments/%s/runtime-summary", appSeg, envSeg)
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
	case "pods":
		fs := newRuntimeFlagSet("delivery applications pods", args, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, false, false)
		appEnvID := fs.String("application-environment-id", "", "application environment binding ID")
		serviceID := fs.String("service-id", "", "application service ID")
		positionals, err := parseHostInterspersedFlags(fs, args)
		if err != nil {
			return err
		}
		if len(positionals) != 1 {
			return usageError{message: "delivery applications pods requires one application ID"}
		}
		appSeg, err := requireOpsSegment(positionals[0], "application ID")
		if err != nil {
			return err
		}
		envSeg, err := requireOpsSegment(*appEnvID, "--application-environment-id")
		if err != nil {
			return err
		}
		svcSeg, err := requireOpsSegment(*serviceID, "--service-id")
		if err != nil {
			return err
		}
		path := fmt.Sprintf("/api/v1/applications/%s/application-environments/%s/services/%s/pods", appSeg, envSeg, svcSeg)
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
	default:
		return usageError{message: fmt.Sprintf("unknown delivery applications action %q", action)}
	}
}

func runDeliveryTemplateUpdates(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "delivery template-updates requires targets, preview, previews, batch, policies, or save-policy"}
	}
	const base = "/api/v1/delivery/template-updates"
	action, rest := args[0], args[1:]
	switch action {
	case "targets":
		return runSimpleOpsGet(ctx, "delivery template-updates targets", base+"/targets", rest, rt)
	case "preview":
		return runSimpleOpsPost(ctx, "delivery template-updates preview", base+"/previews", rest, rt, true, true, "")
	case "previews":
		return runNamedOpsGet(ctx, "delivery template-updates previews", base+"/previews/%s", "preview ID", rest, rt)
	case "batch":
		return runNamedOpsAction(ctx, "delivery template-updates batch", base+"/previews/%s/batches", "preview ID", rest, rt, true)
	case "policies":
		return runSimpleOpsGet(ctx, "delivery template-updates policies", base+"/policies", rest, rt)
	case "save-policy":
		return runSimpleOpsPut(ctx, "delivery template-updates save-policy", base+"/policies", rest, rt, "Save delivery template update policy?")
	default:
		return usageError{message: fmt.Sprintf("unknown delivery template-updates command %q", action)}
	}
}
