package bootstrap

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	appsystemintegration "github.com/opensoha/soha/internal/application/systemintegration"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domain "github.com/opensoha/soha/internal/domain/systemintegration"
	giteainfra "github.com/opensoha/soha/internal/infrastructure/gitea"
	githubinfra "github.com/opensoha/soha/internal/infrastructure/github"
	gitlabinfra "github.com/opensoha/soha/internal/infrastructure/gitlab"
	pipelinewebhookinfra "github.com/opensoha/soha/internal/infrastructure/pipelinewebhook"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/netguard"
)

type gitLabSourceAdapterFactory struct{}

func (gitLabSourceAdapterFactory) Build(item domain.Integration, credentials map[string]string, client *http.Client) (appsystemintegration.SourceAdapter, error) {
	config := integrationConfiguration(item)
	perPage, _ := strconv.Atoi(config["per_page"])
	timeout, _ := time.ParseDuration(config["timeout"])
	token := credentials["token"]
	oauthMode := strings.EqualFold(config["auth_mode"], "oauth")
	if oauthMode {
		token = credentials["access_token"]
	}
	return gitlabinfra.NewWithOptions(gitlabinfra.Options{
		// The service applies the enabled gate for normal source operations. Keep
		// the adapter active so administrators can test a disabled connection.
		Enabled: true, BaseURL: config["base_url"], Token: token, Bearer: oauthMode,
		GroupID: config["group_id"], PerPage: perPage, Timeout: timeout, HTTPClient: client,
	}), nil
}

type gitHubSourceAdapterFactory struct{}

func (gitHubSourceAdapterFactory) Build(item domain.Integration, credentials map[string]string, client *http.Client) (appsystemintegration.SourceAdapter, error) {
	config := integrationConfiguration(item)
	perPage, _ := strconv.Atoi(config["per_page"])
	timeout, _ := time.ParseDuration(config["timeout"])
	return githubinfra.NewWithOptions(githubinfra.Options{
		Enabled: true, BaseURL: config["base_url"], Token: credentials["token"],
		Org: config["org"], PerPage: perPage, Timeout: timeout, HTTPClient: client,
	}), nil
}

type giteaSourceAdapterFactory struct{}

func (giteaSourceAdapterFactory) Build(item domain.Integration, credentials map[string]string, client *http.Client) (appsystemintegration.SourceAdapter, error) {
	config := integrationConfiguration(item)
	perPage, _ := strconv.Atoi(config["per_page"])
	timeout, _ := time.ParseDuration(config["timeout"])
	return giteainfra.NewWithOptions(giteainfra.Options{
		Enabled: true, BaseURL: config["base_url"], Token: credentials["token"],
		Org: config["org"], PerPage: perPage, Timeout: timeout, HTTPClient: client,
	}), nil
}

type pipelineWebhookAdapterFactory struct{}

func (pipelineWebhookAdapterFactory) Build(item domain.Integration, credentials map[string]string, client *http.Client) (domainbuild.PipelineProvider, error) {
	config := integrationConfiguration(item)
	timeout, _ := time.ParseDuration(config["timeout"])
	return pipelinewebhookinfra.NewWithOptions(pipelinewebhookinfra.Options{
		Enabled:       true,
		BaseURL:       config["base_url"],
		Token:         credentials["token"],
		SigningSecret: credentials["signing_secret"],
		DispatchPath:  config["dispatch_path"],
		StatusPath:    config["status_path"],
		CancelPath:    config["cancel_path"],
		LookupPath:    config["lookup_path"],
		Timeout:       timeout,
		HTTPClient:    client,
	}), nil
}

type pipelineWebhookTesterFactory struct{}

func (pipelineWebhookTesterFactory) Capabilities() []string {
	return []string{"dispatch", "lookup", "status", "cancel"}
}

func (pipelineWebhookTesterFactory) Build(item domain.Integration, credentials map[string]string) (appsystemintegration.ConnectionTester, error) {
	config := integrationConfiguration(item)
	return pinnedWebhookPipelineTester{item: item, config: config, credentials: credentials}, nil
}

type pinnedWebhookPipelineTester struct {
	item        domain.Integration
	config      map[string]string
	credentials map[string]string
}

func (t pinnedWebhookPipelineTester) TestConnection(ctx context.Context) error {
	baseURL := strings.TrimRight(t.config["base_url"], "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return fmt.Errorf("%w: webhook pipeline base_url must be an HTTPS URL", apperrors.ErrInvalidArgument)
	}
	port := parsed.Port()
	if port == "" {
		port = "443"
	}
	var allowed []netip.Prefix
	for _, value := range strings.FieldsFunc(t.config["git_allowed_cidrs"], func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		prefix, err := netip.ParsePrefix(value)
		if err != nil || prefix.Addr().Is4In6() {
			return fmt.Errorf("%w: invalid allowed CIDR", apperrors.ErrInvalidArgument)
		}
		allowed = append(allowed, prefix.Masked())
	}
	client, err := netguard.PinnedHTTPSClient(ctx, parsed.Hostname(), port, allowed, t.config["git_ca_certificate"])
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	timeout, _ := time.ParseDuration(t.config["timeout"])
	return pipelinewebhookinfra.NewWithOptions(pipelinewebhookinfra.Options{
		Enabled:       true,
		BaseURL:       baseURL,
		Token:         t.credentials["token"],
		SigningSecret: t.credentials["signing_secret"],
		DispatchPath:  t.config["dispatch_path"],
		StatusPath:    t.config["status_path"],
		CancelPath:    t.config["cancel_path"],
		LookupPath:    t.config["lookup_path"],
		Timeout:       timeout,
		HTTPClient:    client,
	}).TestConnection(ctx)
}

func integrationConfiguration(item domain.Integration) map[string]string {
	result := make(map[string]string, len(item.Configuration))
	for _, field := range item.Configuration {
		result[strings.TrimSpace(field.Key)] = strings.TrimSpace(field.Value)
	}
	return result
}
