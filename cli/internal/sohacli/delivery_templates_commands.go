package sohacli

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func runDeliveryTemplateResource(ctx context.Context, resource string, args []string, rt Runtime) error {
	switch resource {
	case "build-templates":
		return runDeliveryTemplateCRUD(ctx, "delivery build-templates", "/api/v1/build-templates", "build template ID", true, args, rt)
	case "deployment-templates":
		return runDeliveryTemplateCRUD(ctx, "delivery deployment-templates", "/api/v1/deployment-templates", "deployment template ID", false, args, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown delivery template resource %q", resource)}
	}
}

func runDeliveryTemplateCRUD(ctx context.Context, name, basePath, idLabel string, supportsUsage bool, args []string, rt Runtime) error {
	if len(args) == 0 {
		actions := "list, get, create, update, delete, publish, versions, or version"
		if supportsUsage {
			actions = "list, get, create, update, delete, publish, usage, versions, or version"
		}
		return usageError{message: name + " requires " + actions}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, name+" list", basePath, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, name+" get", basePath+"/%s", idLabel, rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, name+" create", basePath, rest, rt, true, false, fmt.Sprintf("Create %s?", idLabel))
	case "update":
		return runNamedOpsPut(ctx, name+" update", basePath+"/%s", idLabel, rest, rt)
	case "delete":
		return runNamedOpsDelete(ctx, name+" delete", basePath+"/%s", idLabel, rest, rt)
	case "publish":
		return runDeliveryTemplatePublish(ctx, name+" publish", basePath, idLabel, rest, rt)
	case "usage":
		if !supportsUsage {
			return usageError{message: name + " does not support usage"}
		}
		return runNamedOpsGet(ctx, name+" usage", basePath+"/%s/usage", idLabel, rest, rt)
	case "versions":
		return runNamedOpsGet(ctx, name+" versions", basePath+"/%s/versions", idLabel, rest, rt)
	case "version":
		return runDeliveryTemplateVersionGet(ctx, name+" version", basePath, idLabel, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown %s action %q", name, action)}
	}
}

func runDeliveryTemplatePublish(ctx context.Context, name, basePath, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	expectedRevision := fs.Int("expected-revision", 0, "positive reviewed template revision to publish")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	idSeg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	hasInput := strings.TrimSpace(opt.inputFile) != "" || strings.TrimSpace(opt.inputJSON) != ""
	var body any
	if *expectedRevision < 0 {
		return usageError{message: name + " requires --expected-revision >= 1"}
	}
	if *expectedRevision > 0 && hasInput {
		return usageError{message: name + " accepts either --expected-revision or --input/--input-json, not both"}
	}
	if *expectedRevision > 0 {
		body = map[string]any{"expectedRevision": *expectedRevision}
	} else if !hasInput {
		return usageError{message: name + " requires --expected-revision >= 1 or --input/--input-json"}
	}
	prompt := fmt.Sprintf("Publish %s %s?", idLabel, terminalLabel(positionals[0]))
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method:        http.MethodPost,
		path:          fmt.Sprintf("%s/%s/publish", basePath, idSeg),
		flags:         opt,
		body:          body,
		requireBody:   body == nil,
		confirmPrompt: prompt,
	})
}

func runDeliveryTemplateVersionGet(ctx context.Context, name, basePath, idLabel string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	version := fs.Int("version", 0, "positive template version number")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: fmt.Sprintf("%s requires one %s", name, idLabel)}
	}
	if *version <= 0 {
		return usageError{message: name + " requires --version >= 1"}
	}
	idSeg, err := requireOpsSegment(positionals[0], idLabel)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("%s/%s/versions/%s", basePath, idSeg, strconv.Itoa(*version))
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method: http.MethodGet,
		path:   path,
		flags:  opt,
	})
}
