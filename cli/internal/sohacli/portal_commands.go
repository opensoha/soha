package sohacli

import (
	"context"
	"fmt"
)

func portalCommandSpec() commandSpec {
	return commandSpec{
		Name:    "portal",
		Usage:   "soha portal <inbox|onboarding> <action> [options]",
		Summary: "Inspect and act on your portal unified inbox and onboarding checklist",
		Examples: []string{
			"soha portal inbox list --profile local",
			"soha portal inbox decide item_1 --input-json '{\"action\":\"approve\"}' --yes --profile local",
			"soha portal onboarding get --profile local",
		},
		Subcommands: []commandSpec{
			{
				Name:    "inbox",
				Usage:   "soha portal inbox <list|decide> [item-id] [options]",
				Summary: "List personal approval/inquiry inbox items or submit a decision",
				Subcommands: []commandSpec{
					{Name: "list", Usage: "soha portal inbox list [--status STATUS] [--limit N] [--profile NAME] [--output json|yaml]", Summary: "List pending or historical portal inbox items"},
					{Name: "decide", Usage: "soha portal inbox decide <item-id> --input FILE|-|--input-json JSON [--yes] [--profile NAME] [--output json|yaml]", Summary: "Submit a decision for one portal inbox item"},
				},
			},
			{
				Name:    "onboarding",
				Usage:   "soha portal onboarding <get|set> [options]",
				Summary: "Read or update personal portal onboarding checklist state",
				Subcommands: []commandSpec{
					{Name: "get", Usage: "soha portal onboarding get [--profile NAME] [--output json|yaml]", Summary: "Read personal portal onboarding state"},
					{Name: "set", Usage: "soha portal onboarding set --input FILE|-|--input-json JSON [--yes] [--profile NAME] [--output json|yaml]", Summary: "Update personal portal onboarding state"},
				},
			},
		},
		Handler: runPortal,
	}
}

func runPortal(ctx context.Context, args []string, rt Runtime) error {
	if len(args) < 2 {
		return usageError{message: "portal requires inbox <list|decide> or onboarding <get|set>"}
	}
	group, action, rest := args[0], args[1], args[2:]
	switch group {
	case "inbox":
		switch action {
		case "list":
			return runSimpleOpsGet(ctx, "portal inbox list", "/api/v1/portal/inbox", rest, rt)
		case "decide":
			return runNamedOpsAction(ctx, "portal inbox decide", "/api/v1/portal/inbox/%s/decide", "inbox item ID", rest, rt, true)
		default:
			return usageError{message: fmt.Sprintf("unknown portal inbox action %q; expected list or decide", action)}
		}
	case "onboarding":
		switch action {
		case "get":
			return runSimpleOpsGet(ctx, "portal onboarding get", "/api/v1/portal/onboarding", rest, rt)
		case "set":
			return runSimpleOpsPut(ctx, "portal onboarding set", "/api/v1/portal/onboarding/state", rest, rt, "Update portal onboarding state?")
		default:
			return usageError{message: fmt.Sprintf("unknown portal onboarding action %q; expected get or set", action)}
		}
	default:
		return usageError{message: fmt.Sprintf("unknown portal group %q; expected inbox or onboarding", group)}
	}
}
