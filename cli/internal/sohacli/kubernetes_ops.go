package sohacli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func runKubernetesOverview(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("k8s overview", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	cluster := fs.String("cluster-id", "", "Soha cluster ID")
	namespace := fs.String("namespace", "", "optional namespace filter")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "k8s overview does not accept positional arguments"}
	}
	base, err := kubernetesClusterPath(*cluster)
	if err != nil {
		return err
	}
	path := kubernetesQuery(base+"/workloads/overview", strings.TrimSpace(*namespace))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
}

func runKubernetesTLSCerts(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "k8s tls-certs requires list, retry, or secret-cert"}
	}
	action, rest := args[0], args[1:]
	switch action {
	case "list":
		return runKubernetesTLSCertsList(ctx, rest, rt)
	case "retry":
		return runKubernetesTLSCertsRetry(ctx, rest, rt)
	case "secret-cert":
		return runKubernetesSecretCertificate(ctx, rest, rt)
	default:
		return usageError{message: fmt.Sprintf("unknown k8s tls-certs action %q; expected list, retry, or secret-cert", action)}
	}
}

func runKubernetesTLSCertsList(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("k8s tls-certs list", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	cluster := fs.String("cluster-id", "", "Soha cluster ID")
	namespace := fs.String("namespace", "", "optional namespace filter")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "k8s tls-certs list does not accept positional arguments"}
	}
	base, err := kubernetesClusterPath(*cluster)
	if err != nil {
		return err
	}
	path := kubernetesQuery(base+"/network/tls-certificates", strings.TrimSpace(*namespace))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
}

func runKubernetesTLSCertsRetry(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("k8s tls-certs retry", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, true, true)
	cluster := fs.String("cluster-id", "", "Soha cluster ID")
	namespace := fs.String("namespace", "", "certificate namespace")
	uid := fs.String("uid", "", "reviewed Certificate UID")
	resourceVersion := fs.String("resource-version", "", "reviewed Certificate resourceVersion")
	secretName := fs.String("secret-name", "", "bound TLS Secret name")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: "k8s tls-certs retry requires one certificate name"}
	}
	base, err := kubernetesClusterPath(*cluster)
	if err != nil {
		return err
	}
	nsSegment, err := requireOpsSegment(*namespace, "--namespace")
	if err != nil {
		return err
	}
	nameSegment, err := requireOpsSegment(positionals[0], "certificate name")
	if err != nil {
		return err
	}
	var body any
	if strings.TrimSpace(*uid) != "" || strings.TrimSpace(*resourceVersion) != "" || strings.TrimSpace(*secretName) != "" {
		body = map[string]any{
			"uid":             strings.TrimSpace(*uid),
			"resourceVersion": strings.TrimSpace(*resourceVersion),
			"secretName":      strings.TrimSpace(*secretName),
		}
	}
	path := fmt.Sprintf("%s/network/tls-certificates/%s/%s/retry", base, nsSegment, nameSegment)
	prompt := fmt.Sprintf("Retry TLS certificate %s/%s in cluster %s?", terminalLabel(*namespace), terminalLabel(positionals[0]), terminalLabel(*cluster))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodPost, path: path, flags: opt, body: body, allowBody: body == nil, confirmPrompt: prompt})
}

func runKubernetesSecretCertificate(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("k8s tls-certs secret-cert", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	cluster := fs.String("cluster-id", "", "Soha cluster ID")
	namespace := fs.String("namespace", "default", "Secret namespace")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 1 {
		return usageError{message: "k8s tls-certs secret-cert requires one Secret name"}
	}
	base, err := kubernetesClusterPath(*cluster)
	if err != nil {
		return err
	}
	nameSegment, err := requireOpsSegment(positionals[0], "secret name")
	if err != nil {
		return err
	}
	path := kubernetesQuery(base+"/configuration/secrets/"+nameSegment+"/certificate", strings.TrimSpace(*namespace))
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
}

func runKubernetesFinOps(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("k8s finops", args, rt)
	var opt opsCommonFlags
	registerOpsCommonFlags(fs, &opt, false, false)
	cluster := fs.String("cluster-id", "", "Soha cluster ID")
	namespace := fs.String("namespace", "default", "workload namespace")
	window := fs.String("window", "", "optional evaluation window")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 2 {
		return usageError{message: "k8s finops requires KIND and NAME"}
	}
	base, err := kubernetesClusterPath(*cluster)
	if err != nil {
		return err
	}
	kindSegment, err := requireOpsSegment(positionals[0], "workload kind")
	if err != nil {
		return err
	}
	nameSegment, err := requireOpsSegment(positionals[1], "workload name")
	if err != nil {
		return err
	}
	query := url.Values{}
	if ns := strings.TrimSpace(*namespace); ns != "" {
		query.Set("namespace", ns)
	}
	if w := strings.TrimSpace(*window); w != "" {
		query.Set("window", w)
	}
	path := appendOpsQuery(fmt.Sprintf("%s/workloads/%s/%s/finops", base, kindSegment, nameSegment), query)
	return executeOpsRequest(ctx, rt, opsRequestSpec{method: http.MethodGet, path: path, flags: opt})
}
