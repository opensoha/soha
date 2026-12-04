package sohacli

import (
	"context"
	"fmt"
	"net/http"
)

func runNetworkAccessInfra(ctx context.Context, resource string, args []string, rt Runtime) error {
	switch resource {
	case "sites":
		return runNetworkAccessSites(ctx, args, rt)
	case "gateways":
		return runNetworkAccessGateways(ctx, args, rt)
	case "radius-pools":
		return runNetworkAccessRadiusPools(ctx, args, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access infrastructure resource %q", resource)}
	}
}

func runNetworkAccessSites(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access sites requires list, get, create, update, or delete"}
	}
	const base = "/api/v1/network-access/sites"
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access sites list", base, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "network-access sites get", base+"/%s", "site ID", rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, "network-access sites create", base, rest, rt, true, false, "Create network access site?")
	case "update":
		return runNamedOpsPut(ctx, "network-access sites update", base+"/%s", "site ID", rest, rt)
	case "delete":
		return runNamedOpsDelete(ctx, "network-access sites delete", base+"/%s", "site ID", rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access sites action %q", action)}
	}
}

func runNetworkAccessGateways(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access gateways requires list, get, create, or update"}
	}
	const base = "/api/v1/network-access/gateways"
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access gateways list", base, rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "network-access gateways get", base+"/%s", "gateway ID", rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, "network-access gateways create", base, rest, rt, true, false, "Create network access gateway?")
	case "update":
		return runNamedOpsPut(ctx, "network-access gateways update", base+"/%s", "gateway ID", rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access gateways action %q", action)}
	}
}

func runNetworkAccessRadiusPools(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "network-access radius-pools requires list, options, get, create, configure, or control"}
	}
	const base = "/api/v1/network-access/radius-pools"
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runSimpleOpsGet(ctx, "network-access radius-pools list", base, rest, rt)
	case "options":
		return runSimpleOpsGet(ctx, "network-access radius-pools options", base+"/options", rest, rt)
	case "get":
		return runNamedOpsGet(ctx, "network-access radius-pools get", base+"/%s", "RADIUS pool ID", rest, rt)
	case "create":
		return runSimpleOpsPost(ctx, "network-access radius-pools create", base, rest, rt, true, false, "Create RADIUS service pool?")
	case "configure":
		return runNamedOpsPut(ctx, "network-access radius-pools configure", base+"/%s/configuration", "RADIUS pool ID", rest, rt)
	case "control":
		return runNetworkAccessRadiusPoolControl(ctx, base, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown network-access radius-pools action %q", action)}
	}
}

func runNetworkAccessRadiusPoolControl(ctx context.Context, base string, args []string, rt Runtime) error {
	const name = "network-access radius-pools control"
	fs := newRuntimeFlagSet(name, args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: name + " requires one RADIUS pool ID"}
	}
	seg, err := requireOpsSegment(positionals[0], "RADIUS pool ID")
	if err != nil {
		return err
	}
	return executeOpsRequest(ctx, rt, opsRequestSpec{
		method:        http.MethodPost,
		path:          fmt.Sprintf("%s/%s/control", base, seg),
		flags:         opt,
		requireBody:   true,
		confirmPrompt: fmt.Sprintf("Run %s for %s?", name, terminalLabel(positionals[0])),
	})
}
