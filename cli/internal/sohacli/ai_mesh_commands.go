package sohacli

import (
	"context"
	"fmt"
	"net/http"
)

const assistantMeshBasePath = "/api/v1/copilot/assistant-mesh"

func aiMeshCommandSpec() commandSpec {
	return commandSpec{
		Name:    "mesh",
		Usage:   "soha ai mesh <assets|profile|inquiries|delegations|inheritance> <action> [options]",
		Summary: "Operate Heya assistant mesh assets, reception profile, colleague inquiries, delegations, and inheritance",
		Subcommands: []commandSpec{
			catalogSpec("assets", "soha ai mesh assets <list|get|create|update|extract|action> [ASSET_ID] [ACTION] [options]", "Manage published and draft Heya mesh assets", "list", "get", "create", "update", "extract", "action"),
			catalogSpec("profile", "soha ai mesh profile <get|set> [options]", "Read or update your Heya assistant reception profile", "get", "set"),
			catalogSpec("inquiries", "soha ai mesh inquiries <list|get|ask|preview|reply|reply-and-publish|reuse-feedback> [INQUIRY_ID] [options]", "List, ask, preview, or answer colleague assistant inquiries", "list", "get", "ask", "preview", "reply", "reply-and-publish", "reuse-feedback"),
			catalogSpec("delegations", "soha ai mesh delegations <list|get|create|approve|decline|claim|report|deliver> [DELEGATION_ID] [options]", "Operate cross-assistant task delegations", "list", "get", "create", "approve", "decline", "claim", "report", "deliver"),
			catalogSpec("inheritance", "soha ai mesh inheritance <list|transfer|retire> [options]", "Inspect, transfer, or retire inherited Heya mesh assets", "list", "transfer", "retire"),
		},
	}
}

func runAIMesh(ctx context.Context, args []string, rt Runtime) error {
	if len(args) < 2 {
		return usageError{message: "ai mesh requires assets, profile, inquiries, delegations, or inheritance and an action"}
	}
	group, action, rest := args[0], args[1], args[2:]
	switch group {
	case "assets":
		return runAIMeshAssets(ctx, action, rest, rt)
	case "profile":
		return runAIMeshProfile(ctx, action, rest, rt)
	case "inquiries":
		return runAIMeshInquiries(ctx, action, rest, rt)
	case "delegations":
		return runAIMeshDelegations(ctx, action, rest, rt)
	case "inheritance":
		return runAIMeshInheritance(ctx, action, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown ai mesh group %q", group)}
	}
}

func runAIMeshAssets(ctx context.Context, action string, args []string, rt Runtime) error {
	const base = assistantMeshBasePath + "/assets"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "ai mesh assets list", base, args, rt)
	case "get":
		return runNamedOpsGet(ctx, "ai mesh assets get", base+"/%s", "asset ID", args, rt)
	case "create":
		return runSimpleOpsPost(ctx, "ai mesh assets create", base, args, rt, true, false, "Create assistant mesh asset?")
	case "update":
		return runNamedOpsPut(ctx, "ai mesh assets update", base+"/%s", "asset ID", args, rt)
	case "extract":
		return runSimpleOpsPost(ctx, "ai mesh assets extract", base+"/extract", args, rt, true, false, "Extract assistant mesh asset draft?")
	case "action":
		fs := newRuntimeFlagSet("ai mesh assets action", args, rt)
		var opt opsCommonFlags
		registerOpsCommonFlags(fs, &opt, true, true)
		positionals, err := parseHostInterspersedFlags(fs, args)
		if err != nil {
			return err
		}
		if len(positionals) != 2 {
			return usageError{message: "ai mesh assets action requires ASSET_ID and ACTION"}
		}
		assetSeg, err := requireOpsSegment(positionals[0], "asset ID")
		if err != nil {
			return err
		}
		actSeg, err := requireOpsSegment(positionals[1], "asset action")
		if err != nil {
			return err
		}
		path := fmt.Sprintf("%s/%s/actions/%s", base, assetSeg, actSeg)
		prompt := fmt.Sprintf("Run asset action %s on %s?", terminalLabel(positionals[1]), terminalLabel(positionals[0]))
		return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, allowBody: true, confirmPrompt: prompt})
	default:
		return usageError{message: fmt.Sprintf("unknown ai mesh assets action %q", action)}
	}
}

func runAIMeshProfile(ctx context.Context, action string, args []string, rt Runtime) error {
	const path = assistantMeshBasePath + "/profile"
	switch action {
	case "get":
		return runSimpleOpsGet(ctx, "ai mesh profile get", path, args, rt)
	case "set":
		return runSimpleOpsPut(ctx, "ai mesh profile set", path, args, rt, "Update assistant mesh reception profile?")
	default:
		return usageError{message: "ai mesh profile supports get or set"}
	}
}

func runAIMeshInquiries(ctx context.Context, action string, args []string, rt Runtime) error {
	const base = assistantMeshBasePath + "/inquiries"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "ai mesh inquiries list", base, args, rt)
	case "get":
		return runNamedOpsGet(ctx, "ai mesh inquiries get", base+"/%s", "inquiry ID", args, rt)
	case "ask":
		return runSimpleOpsPost(ctx, "ai mesh inquiries ask", base, args, rt, true, false, "Submit colleague assistant inquiry?")
	case "preview":
		return runSimpleOpsPost(ctx, "ai mesh inquiries preview", base+"/preview", args, rt, true, true, "")
	case "reply":
		return runNamedOpsAction(ctx, "ai mesh inquiries reply", base+"/%s/reply", "inquiry ID", args, rt, true)
	case "reply-and-publish":
		return runNamedOpsAction(ctx, "ai mesh inquiries reply-and-publish", base+"/%s/reply-and-publish", "inquiry ID", args, rt, true)
	case "reuse-feedback":
		return runNamedOpsPut(ctx, "ai mesh inquiries reuse-feedback", base+"/%s/reuse-feedback", "inquiry ID", args, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown ai mesh inquiries action %q", action)}
	}
}

func runAIMeshDelegations(ctx context.Context, action string, args []string, rt Runtime) error {
	const base = assistantMeshBasePath + "/delegations"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "ai mesh delegations list", base, args, rt)
	case "get":
		return runNamedOpsGet(ctx, "ai mesh delegations get", base+"/%s", "delegation ID", args, rt)
	case "create":
		return runSimpleOpsPost(ctx, "ai mesh delegations create", base, args, rt, true, false, "Create assistant mesh delegation?")
	case "approve", "decline", "claim", "report", "deliver":
		return runNamedOpsAction(ctx, "ai mesh delegations "+action, base+"/%s/"+action, "delegation ID", args, rt, true)
	default:
		return usageError{message: fmt.Sprintf("unknown ai mesh delegations action %q", action)}
	}
}

func runAIMeshInheritance(ctx context.Context, action string, args []string, rt Runtime) error {
	const base = assistantMeshBasePath + "/governance/inheritance"
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "ai mesh inheritance list", base, args, rt)
	case "transfer":
		return runSimpleOpsPost(ctx, "ai mesh inheritance transfer", base, args, rt, true, false, "Transfer inherited Heya assets?")
	case "retire":
		return runSimpleOpsPost(ctx, "ai mesh inheritance retire", base+"/retire", args, rt, true, false, "Retire inherited Heya assets?")
	default:
		return usageError{message: "ai mesh inheritance supports list, transfer, or retire"}
	}
}
