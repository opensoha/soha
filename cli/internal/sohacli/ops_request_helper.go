package sohacli

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type opsCommonFlags struct {
	profile   string
	output    string
	inputFile string
	inputJSON string
	yes       bool
}

type opsRequestSpec struct {
	method        string
	path          string
	flags         opsCommonFlags
	body          any
	allowBody     bool
	requireBody   bool
	confirmPrompt string
}

func registerOpsCommonFlags(fs flagRegistry, opt *opsCommonFlags, withInput, withYes bool) {
	fs.StringVar(&opt.profile, "profile", "", "profile name")
	fs.StringVar(&opt.output, "output", "json", "output format: json or yaml")
	if withInput {
		fs.StringVar(&opt.inputFile, "input", "", "JSON request file, or - for stdin")
		fs.StringVar(&opt.inputJSON, "input-json", "", "inline JSON request object")
	}
	if withYes {
		fs.BoolVar(&opt.yes, "yes", false, "skip confirmation prompt; server authorization and approvals still apply")
	}
}

type flagRegistry interface {
	StringVar(p *string, name string, value string, usage string)
	BoolVar(p *bool, name string, value bool, usage string)
}

func requireOpsSegment(value, label string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if !kubernetesSegment(trimmed) {
		return "", usageError{message: fmt.Sprintf("%s must be a single path segment without whitespace or slashes", label)}
	}
	return url.PathEscape(trimmed), nil
}

func appendOpsQuery(path string, query url.Values) string {
	encoded := query.Encode()
	if encoded == "" {
		return path
	}
	return path + "?" + encoded
}

func setBoundedLimitQuery(query url.Values, limit, minVal, maxVal int) error {
	if limit < minVal || limit > maxVal {
		return usageError{message: fmt.Sprintf("--limit must be between %d and %d", minVal, maxVal)}
	}
	query.Set("limit", strconv.Itoa(limit))
	return nil
}

func executeOpsRequest(ctx context.Context, rt Runtime, spec opsRequestSpec) error {
	format, client, err := computeOutputClient(ctx, rt, spec.flags.profile, spec.flags.output)
	if err != nil {
		return err
	}
	body := spec.body
	if body == nil && (spec.allowBody || spec.requireBody) {
		hasFile := strings.TrimSpace(spec.flags.inputFile) != ""
		hasInline := strings.TrimSpace(spec.flags.inputJSON) != ""
		if hasFile && hasInline {
			return usageError{message: "provide at most one of --input FILE|- or --input-json JSON"}
		}
		if spec.requireBody && !hasFile && !hasInline {
			return usageError{message: "provide exactly one of --input FILE|- or --input-json JSON"}
		}
		if hasFile || hasInline {
			parsed, err := readJSONInput(rt, spec.flags.inputFile, spec.flags.inputJSON)
			if err != nil {
				return fmt.Errorf("cannot read JSON input: %w", err)
			}
			body = parsed
		}
	}
	if spec.confirmPrompt != "" {
		if err := confirmWorkbenchAction(rt, spec.flags.yes, spec.confirmPrompt); err != nil {
			return err
		}
	}
	var out any
	if err := client.doJSON(ctx, spec.method, spec.path, client.Token, nil, body, &out); err != nil {
		return err
	}
	if out == nil {
		out = map[string]any{"success": true}
	}
	return writeComputeResult(rt.Out, format, out, nil)
}
