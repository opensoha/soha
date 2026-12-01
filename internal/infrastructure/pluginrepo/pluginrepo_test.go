package pluginrepo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func response(status int, body string) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Header:        http.Header{},
	}
}

func redirect(location string) *http.Response {
	response := response(http.StatusFound, "")
	response.Header.Set("Location", location)
	return response
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func newTestSource(t *testing.T, transport http.RoundTripper, options Options) *MultiSource {
	t.Helper()
	options.HTTPTransport = transport
	source, err := NewMultiSource(options)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestGiteaResolveReleaseAssetsAndManifest(t *testing.T) {
	commit := strings.Repeat("a", 40)
	manifest := []byte(`{"id":"demo","version":"1.2.0"}`)
	asset := []byte("backend-binary")
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "gitea.corp":
			switch request.URL.Path {
			case "/api/v1/repos/acme/demo/releases":
				return response(http.StatusOK, mustJSON(t, []map[string]any{{
					"tag_name": "v1.2.0", "draft": false, "prerelease": false,
					"published_at": "2026-01-02T03:04:05Z",
				}})), nil
			case "/api/v1/repos/acme/demo/git/commits/v1.2.0":
				return response(http.StatusOK, mustJSON(t, map[string]any{"sha": commit})), nil
			case "/api/v1/repos/acme/demo/releases/tags/v1.2.0":
				return response(http.StatusOK, mustJSON(t, map[string]any{
					"tag_name": "v1.2.0",
					"draft":    false,
					"assets": []map[string]any{{
						"id": 1, "name": "plugin-linux-amd64", "size": len(asset),
						"browser_download_url": "https://gitea.corp/acme/demo/releases/download/v1.2.0/plugin-linux-amd64",
					}},
				})), nil
			case "/acme/demo/raw/commit/" + commit + "/plugin.manifest.json":
				return response(http.StatusOK, string(manifest)), nil
			case "/acme/demo/releases/download/v1.2.0/plugin-linux-amd64":
				return response(http.StatusOK, string(asset)), nil
			}
		}
		return response(http.StatusNotFound, ""), nil
	})
	source := newTestSource(t, transport, Options{})

	kind, canonical, pinned, resolvedCommit, err := source.Resolve(context.Background(), "gitea", "https://gitea.corp/acme/demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindGitea || canonical != "https://gitea.corp/acme/demo" || pinned != "refs/tags/v1.2.0" || resolvedCommit != commit {
		t.Fatalf("resolve = %q %q %q %q", kind, canonical, pinned, resolvedCommit)
	}
	raw, err := source.FetchManifest(context.Background(), kind, canonical, commit)
	if err != nil || !bytes.Equal(raw, manifest) {
		t.Fatalf("manifest = %q, %v", raw, err)
	}
	releases, err := source.MatchingReleases(context.Background(), domainplugin.PluginRepositoryPreviewSource{
		Kind: KindGitea, CanonicalSource: canonical, PinnedRef: pinned, CommitSha: commit,
	}, "1.2.0")
	if err != nil || len(releases) != 1 || !releases[0].HasAsset("plugin-linux-amd64") {
		t.Fatalf("matching releases = %#v, %v", releases, err)
	}
	var output bytes.Buffer
	if err := source.CopyReleaseAsset(context.Background(), releases[0], "plugin-linux-amd64", 1024, &output); err != nil || !bytes.Equal(output.Bytes(), asset) {
		t.Fatalf("asset = %q, %v", output.Bytes(), err)
	}
}

func TestGiteaCanonicalURLForms(t *testing.T) {
	commit := strings.Repeat("b", 40)
	valid := map[string]struct {
		url      string
		ref      string
		release  bool
		embedded bool
	}{
		"bare":        {"https://gitea.corp:3000/acme/demo", "", false, false},
		"release tag": {"https://gitea.corp/acme/demo/releases/tag/v1.2.0", "v1.2.0", true, false},
		"branch":      {"https://gitea.corp/acme/demo/src/branch/main", "main", false, false},
		"tag":         {"https://gitea.corp/acme/demo/src/tag/v1.2.0", "v1.2.0", true, false},
		"commit":      {"https://gitea.corp/acme/demo/src/commit/" + commit, commit, false, true},
	}
	for name, item := range valid {
		t.Run(name, func(t *testing.T) {
			repository, err := parseGiteaRepository(item.url, "")
			if err != nil {
				t.Fatal(err)
			}
			if repository.canonical != "https://gitea.corp:3000/acme/demo" && repository.canonical != "https://gitea.corp/acme/demo" {
				t.Fatalf("canonical = %q", repository.canonical)
			}
			if repository.ref != item.ref || repository.release != item.release {
				t.Fatalf("ref = %q release = %v", repository.ref, repository.release)
			}
		})
	}
	invalid := []string{
		"https://gitea.corp/acme/demo/src/commit/" + commit + "/sub/path",
		"https://gitea.corp/acme/demo/raw/commit/" + commit + "/plugin.manifest.json",
		"https://gitea.corp/acme/demo.git",
		"https://gitea.corp/acme/demo?ref=main",
		"https://gitea.corp/acme/demo#readme",
		"https://user:pass@gitea.corp/acme/demo",
		"http://gitea.corp/acme/demo",
		"https://gitea.corp/acme/demo/src/commit/not-a-sha",
	}
	for _, raw := range invalid {
		if _, err := parseGiteaRepository(raw, ""); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("parseGiteaRepository(%q) = %v", raw, err)
		}
	}
}

func TestGitLabResolveReleaseAssetsAndManifest(t *testing.T) {
	commit := strings.Repeat("c", 40)
	manifest := []byte(`{"id":"demo","version":"1.2.0"}`)
	asset := []byte("gitlab-asset")
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		path := request.URL.Path
		switch {
		case path == "/api/v4/projects/acme/sub/demo/releases":
			return response(http.StatusOK, mustJSON(t, []map[string]any{{
				"tag_name": "v1.2.0", "upcoming_release": false, "released_at": "2026-01-02T03:04:05Z",
			}})), nil
		case path == "/api/v4/projects/acme/sub/demo/repository/commits/v1.2.0":
			return response(http.StatusOK, mustJSON(t, map[string]any{"id": commit})), nil
		case path == "/api/v4/projects/acme/sub/demo/releases/v1.2.0":
			return response(http.StatusOK, mustJSON(t, map[string]any{
				"tag_name": "v1.2.0",
				"assets": map[string]any{"links": []map[string]any{{
					"name":             "plugin-linux-amd64",
					"url":              "https://gitlab.corp/acme/sub/demo/-/releases/v1.2.0/downloads/plugin-linux-amd64",
					"direct_asset_url": "https://gitlab.corp/acme/sub/demo/-/releases/v1.2.0/downloads/plugin-linux-amd64",
				}}},
			})), nil
		case path == "/api/v4/projects/acme/sub/demo/repository/files/plugin.manifest.json/raw":
			if request.URL.Query().Get("ref") != commit {
				return response(http.StatusBadRequest, ""), nil
			}
			return response(http.StatusOK, string(manifest)), nil
		case path == "/acme/sub/demo/-/releases/v1.2.0/downloads/plugin-linux-amd64":
			return response(http.StatusOK, string(asset)), nil
		default:
			return response(http.StatusNotFound, ""), nil
		}
	})
	source := newTestSource(t, transport, Options{})

	kind, canonical, pinned, resolvedCommit, err := source.Resolve(context.Background(), "gitlab", "https://gitlab.corp/acme/sub/demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindGitLab || canonical != "https://gitlab.corp/acme/sub/demo" || pinned != "refs/tags/v1.2.0" || resolvedCommit != commit {
		t.Fatalf("resolve = %q %q %q %q", kind, canonical, pinned, resolvedCommit)
	}
	raw, err := source.FetchManifest(context.Background(), kind, canonical, commit)
	if err != nil || !bytes.Equal(raw, manifest) {
		t.Fatalf("manifest = %q, %v", raw, err)
	}
	releases, err := source.MatchingReleases(context.Background(), domainplugin.PluginRepositoryPreviewSource{
		Kind: KindGitLab, CanonicalSource: canonical, PinnedRef: pinned, CommitSha: commit,
	}, "1.2.0")
	if err != nil || len(releases) != 1 || !releases[0].HasAsset("plugin-linux-amd64") {
		t.Fatalf("matching releases = %#v, %v", releases, err)
	}
	var output bytes.Buffer
	if err := source.CopyReleaseAsset(context.Background(), releases[0], "plugin-linux-amd64", 1024, &output); err != nil || !bytes.Equal(output.Bytes(), asset) {
		t.Fatalf("asset = %q, %v", output.Bytes(), err)
	}
}

func TestGitLabCanonicalURLForms(t *testing.T) {
	commit := strings.Repeat("d", 40)
	valid := map[string]struct {
		url     string
		ref     string
		release bool
	}{
		"bare":    {"https://gitlab.corp/group/sub/demo", "", false},
		"release": {"https://gitlab.corp/group/sub/demo/-/releases/v1.2.0", "v1.2.0", true},
		"tree":    {"https://gitlab.corp/group/sub/demo/-/tree/main", "main", false},
		"commit":  {"https://gitlab.corp/group/sub/demo/-/commit/" + commit, commit, false},
	}
	for name, item := range valid {
		t.Run(name, func(t *testing.T) {
			repository, err := parseGitLabRepository(item.url, "")
			if err != nil {
				t.Fatal(err)
			}
			if repository.canonical != "https://gitlab.corp/group/sub/demo" || repository.ref != item.ref || repository.release != item.release {
				t.Fatalf("repository = %#v", repository)
			}
		})
	}
	invalid := []string{
		"https://gitlab.corp/group/demo/-/blob/main/plugin.manifest.json",
		"https://gitlab.corp/group/demo/-/commit/not-a-sha",
		"https://gitlab.corp/group/demo.git",
		"https://gitlab.corp/group/demo?ref=main",
		"https://gitlab.corp/group/demo#readme",
		"https://user:pass@gitlab.corp/group/demo",
		"http://gitlab.corp/group/demo",
	}
	for _, raw := range invalid {
		if _, err := parseGitLabRepository(raw, ""); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("parseGitLabRepository(%q) = %v", raw, err)
		}
	}
}

func TestHTTPSDescriptorPinsCommitAndVerifiesManifest(t *testing.T) {
	commit := strings.Repeat("e", 40)
	manifest := []byte(`{"id":"demo","version":"1.2.0"}`)
	digest := sha256.Sum256(manifest)
	manifestDigest := hex.EncodeToString(digest[:])
	publisher := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	descriptor := map[string]any{
		"schemaVersion":      "soha.plugin-distribution/v1",
		"pluginId":           "demo",
		"version":            "1.2.0",
		"commitSha":          commit,
		"manifestUrl":        "https://plugins.corp/demo/plugin.manifest.json",
		"manifestSha256":     "sha256:" + manifestDigest,
		"attestationUrl":     "https://plugins.corp/demo/soha-plugin-attestation.json",
		"signatureUrl":       "https://plugins.corp/demo/soha-plugin-attestation.sig",
		"publisherPublicKey": publisher,
		"assets": []map[string]any{{
			"name": "plugin-linux-amd64", "url": "https://plugins.corp/demo/plugin-linux-amd64", "byteLength": 7,
		}},
	}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case "https://plugins.corp/demo/soha-plugin-distribution.json":
			return response(http.StatusOK, mustJSON(t, descriptor)), nil
		case "https://plugins.corp/demo/plugin.manifest.json":
			return response(http.StatusOK, string(manifest)), nil
		case "https://plugins.corp/demo/plugin-linux-amd64":
			return response(http.StatusOK, "backend"), nil
		default:
			return response(http.StatusNotFound, ""), nil
		}
	})
	source := newTestSource(t, transport, Options{})

	kind, canonical, pinned, resolvedCommit, err := source.Resolve(context.Background(), "", "https://plugins.corp/demo/soha-plugin-distribution.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindHTTPSDescriptor || canonical != "https://plugins.corp/demo/soha-plugin-distribution.json" || pinned != commit || resolvedCommit != commit {
		t.Fatalf("resolve = %q %q %q %q", kind, canonical, pinned, resolvedCommit)
	}
	raw, err := source.FetchManifest(context.Background(), kind, canonical, commit)
	if err != nil || !bytes.Equal(raw, manifest) {
		t.Fatalf("manifest = %q, %v", raw, err)
	}
	releases, err := source.MatchingReleases(context.Background(), domainplugin.PluginRepositoryPreviewSource{
		Kind: KindHTTPSDescriptor, CanonicalSource: canonical, PinnedRef: pinned, CommitSha: commit,
	}, "v1.2.0")
	if err != nil || len(releases) != 1 {
		t.Fatalf("matching releases = %#v, %v", releases, err)
	}
	for _, name := range []string{"plugin-linux-amd64", AssetAttestation, AssetSignature, AssetPublisher} {
		if !releases[0].HasAsset(name) {
			t.Fatalf("descriptor release missing %s", name)
		}
	}
	var output bytes.Buffer
	if err := source.CopyReleaseAsset(context.Background(), releases[0], "plugin-linux-amd64", 1024, &output); err != nil || output.String() != "backend" {
		t.Fatalf("asset = %q, %v", output.Bytes(), err)
	}
}

func TestHTTPSDescriptorRejectsChecksumMismatch(t *testing.T) {
	commit := strings.Repeat("f", 40)
	descriptor := map[string]any{
		"schemaVersion":  "soha.plugin-distribution/v1",
		"pluginId":       "demo",
		"version":        "1.2.0",
		"commitSha":      commit,
		"manifestUrl":    "https://plugins.corp/demo/plugin.manifest.json",
		"manifestSha256": strings.Repeat("0", 64),
	}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() == "https://plugins.corp/demo/plugin.manifest.json" {
			return response(http.StatusOK, `{"id":"demo","version":"1.2.0"}`), nil
		}
		return response(http.StatusOK, mustJSON(t, descriptor)), nil
	})
	source := newTestSource(t, transport, Options{})
	kind, canonical, _, _, err := source.Resolve(context.Background(), "https-descriptor", "https://plugins.corp/demo/plugin.soha-plugin.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.FetchManifest(context.Background(), kind, canonical, commit); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("checksum mismatch = %v", err)
	}
}

func TestSSRFPolicyBlocksPrivateAndReservedAddresses(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", "10.1.2.3", "172.16.0.1", "192.168.1.1",
		"169.254.169.254", "100.64.0.1", "0.0.0.0", "::", "224.0.0.1", "ff02::1",
		"fe80::1",
	}
	for _, raw := range blocked {
		if allowedAddress(netip.MustParseAddr(raw), false) {
			t.Fatalf("allowedAddress(%s, false) = true", raw)
		}
	}
	public := []string{"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"}
	for _, raw := range public {
		if !allowedAddress(netip.MustParseAddr(raw), false) {
			t.Fatalf("allowedAddress(%s, false) = false", raw)
		}
	}
	if !allowedAddress(netip.MustParseAddr("10.1.2.3"), true) || !allowedAddress(netip.MustParseAddr("100.64.0.1"), true) {
		t.Fatal("enterprise RFC1918/CGNAT allowlist was not honored")
	}
	for _, raw := range []string{"127.0.0.1", "::1", "169.254.169.254", "fe80::1", "0.0.0.0", "ff02::1"} {
		if allowedAddress(netip.MustParseAddr(raw), true) {
			t.Fatalf("allowedAddress(%s, true) = true", raw)
		}
	}
}

func TestAllowedHostsAllowEnterpriseIntranetButNeverMetadata(t *testing.T) {
	lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch host {
		case "gitea.corp":
			return []netip.Addr{netip.MustParseAddr("10.20.30.40")}, nil
		case "metadata.corp":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "public.example":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		default:
			return nil, errors.New("unexpected host")
		}
	}
	var dialed string
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		dialed = address
		return nil, nil
	}
	policy, err := newHostPolicy([]string{"gitea.corp", "metadata.corp"})
	if err != nil {
		t.Fatal(err)
	}
	builder := newHTTPBuilder(policy, nil, lookup, dial)
	if _, err := builder.dialAddress(context.Background(), "tcp", "gitea.corp:443", nil); err != nil || dialed != "10.20.30.40:443" {
		t.Fatalf("intranet dial = %q, %v", dialed, err)
	}
	dialed = ""
	if _, err := builder.dialAddress(context.Background(), "tcp", "metadata.corp:443", nil); !errors.Is(err, ErrEgressBlocked) || dialed != "" {
		t.Fatalf("metadata dial = %q, %v", dialed, err)
	}
	if _, err := builder.dialAddress(context.Background(), "tcp", "public.example:443", nil); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("loopback dial = %v", err)
	}
}

func TestRepositoryCredentialsRequireAllowlistedOrigin(t *testing.T) {
	for _, tc := range []struct {
		kind, header, credential string
	}{
		{"gitea", "Authorization", "token gitea-fixture"},
		{"gitlab", "Private-Token", "gitlab-fixture"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			for _, endpoint := range []struct {
				host, credential string
			}{
				{"public.example", ""},
				{"git.example:3001", ""},
				{"git.example:3000", tc.credential},
				{"trusted.example", tc.credential},
			} {
				t.Run(endpoint.host, func(t *testing.T) {
					options := Options{
						GiteaToken: "gitea-fixture", GitLabToken: "gitlab-fixture",
						AllowedHosts: []string{"git.example:3000", "trusted.example", "cdn.example"},
					}
					transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
						if request.URL.Host == endpoint.host {
							if got := request.Header.Get(tc.header); got != endpoint.credential {
								t.Errorf("origin %s header = %q, want %q", tc.header, got, endpoint.credential)
							}
							return redirect("https://cdn.example/releases"), nil
						}
						if request.URL.Host != "cdn.example" || request.Header.Get("Authorization") != "" || request.Header.Get("Private-Token") != "" {
							t.Errorf("unexpected redirect host or credentials: %s, %v", request.URL.Host, request.Header)
						}
						return response(http.StatusOK, "[]"), nil
					})
					source := newTestSource(t, transport, options)
					if _, err := source.ListReleases(t.Context(), tc.kind, "https://"+endpoint.host+"/acme/demo", 1); err != nil {
						t.Fatal(err)
					}
					client := source.gitea.downloadClient(endpoint.host)
					if tc.kind == "gitlab" {
						client = source.gitlab.downloadClient(endpoint.host)
					}
					if _, err := getBytes(t.Context(), client, "https://"+endpoint.host+"/asset", 1024); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

func TestGitLabListAndResolveStableReleases(t *testing.T) {
	const repository = "https://gitlab.example/acme/demo"
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v4/projects/acme/demo/releases":
			return response(http.StatusOK, `[
				{"tag_name":"v1.3.0","upcoming_release":true},
				{"tag_name":"v1.2.0-rc.1"},
				{"tag_name":"v1.1.0+build.2"}
			]`), nil
		case "/api/v4/projects/acme/demo/repository/commits/v1.1.0+build.2":
			return response(http.StatusOK, mustJSON(t, map[string]string{"id": strings.Repeat("a", 40)})), nil
		}
		t.Errorf("unexpected request path %s", request.URL.Path)
		return response(http.StatusNotFound, ""), nil
	})
	source := newTestSource(t, transport, Options{})
	refs, err := source.ListReleases(t.Context(), SourceTypeGitLab, repository, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs.Refs) != 3 || !refs.Refs[0].Prerelease || !refs.Refs[1].Prerelease || refs.Refs[2].Prerelease ||
		refs.Refs[1].Version != "1.2.0-rc.1" || refs.Refs[2].Version != "1.1.0+build.2" {
		t.Fatalf("unexpected release refs: %#v", refs.Refs)
	}
	_, _, pinned, _, err := source.Resolve(t.Context(), SourceTypeGitLab, repository, "")
	if err != nil || pinned != "refs/tags/v1.1.0+build.2" {
		t.Fatalf("resolved %q, %v", pinned, err)
	}
}

func TestRejectsHTTPDescriptorAndInvalidAllowedHosts(t *testing.T) {
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, ""), nil
	})
	source := newTestSource(t, transport, Options{})
	for _, raw := range []string{"http://plugins.corp/demo/soha-plugin-distribution.json", "http://github.com/acme/demo"} {
		if _, _, _, _, err := source.Resolve(context.Background(), "", raw, ""); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("Resolve(%q) = %v", raw, err)
		}
	}
	for _, host := range []string{"https://gitea.corp", "gitea.corp/path", "user:pass@gitea.corp"} {
		if _, err := NewMultiSource(Options{AllowedHosts: []string{host}}); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("NewMultiSource(AllowedHosts=%q) = %v", host, err)
		}
	}
}

func TestReleaseInventoryKeepsUnknownSizeAssetsVisible(t *testing.T) {
	release := newRelease(map[string]int64{"driver": unknownAssetSize}, func(context.Context, string, int64, io.Writer) error { return nil })
	if !release.HasAsset("driver") {
		t.Fatal("an asset without a published byte length was reported missing")
	}
	if _, known := release.AssetSize("driver"); known {
		t.Fatal("an asset without a published byte length reported a size")
	}
	if release.HasAsset("other") {
		t.Fatal("a missing asset was reported present")
	}
}

func TestHTTPSDescriptorExplicitSourceTypeAcceptsCustomPath(t *testing.T) {
	commit := strings.Repeat("d", 40)
	descriptor := map[string]any{
		"schemaVersion":  "soha.plugin-distribution/v1",
		"pluginId":       "demo",
		"version":        "1.2.0",
		"commitSha":      commit,
		"manifestUrl":    "https://plugins.corp/demo/plugin.manifest.json",
		"manifestSha256": strings.Repeat("a", 64),
	}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() == "https://plugins.corp/demo/latest.json" {
			return response(http.StatusOK, mustJSON(t, descriptor)), nil
		}
		return response(http.StatusNotFound, ""), nil
	})
	source := newTestSource(t, transport, Options{})
	kind, canonical, pinned, resolvedCommit, err := source.Resolve(context.Background(), "https-descriptor", "https://plugins.corp/demo/latest.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindHTTPSDescriptor || canonical != "https://plugins.corp/demo/latest.json" ||
		pinned != commit || resolvedCommit != commit {
		t.Fatalf("resolve = %q %q %q %q", kind, canonical, pinned, resolvedCommit)
	}
}
