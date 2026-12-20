package helmrelease

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestHelmGitSourceConnectionAndCRDOptions(t *testing.T) {
	// ConnectionID is now allowed when well-formed.
	if err := ValidateSource(sohaapi.DeploymentTemplateHelmSource{
		RepositoryURL: "https://charts.example.test", Chart: "app", Version: "1.0.0", ConnectionID: "harbor-prod",
	}); err != nil {
		t.Fatalf("expected valid connectionId to pass: %v", err)
	}
	if err := ValidateSource(sohaapi.DeploymentTemplateHelmSource{
		RepositoryURL: "https://charts.example.test", Chart: "app", Version: "1.0.0", ConnectionID: "bad id",
	}); err == nil {
		t.Fatal("expected invalid connectionId with whitespace to fail")
	}
	// Git source validation.
	gitSrc := sohaapi.DeploymentTemplateHelmSource{
		SourceType:      sohaapi.DeploymentTemplateHelmSourceSourceTypeGit,
		RepositoryURL:   "https://git.example.test/platform/charts.git",
		GitRepositoryID: "repo-1",
		GitRefType:      sohaapi.DeploymentTemplateHelmSourceGitRefTypeTag,
		GitRef:          "v1.2.3",
		ChartPath:       "charts/app",
		Chart:           "app",
		Version:         "1.2.3",
	}
	if err := ValidateSource(gitSrc); err != nil {
		t.Fatalf("expected valid Git source: %v", err)
	}
	badGit := gitSrc
	badGit.ChartPath = "../escape"
	if err := ValidateSource(badGit); err == nil {
		t.Fatal("expected path traversal chartPath to fail")
	}
	commitGit := gitSrc
	commitGit.GitRefType = sohaapi.DeploymentTemplateHelmSourceGitRefTypeCommit
	commitGit.GitRef = "short"
	if err := ValidateSource(commitGit); err == nil {
		t.Fatal("expected short commit ref to fail")
	}

	// CRD archive validation and freezing.
	crdYAML := "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n  name: widgets.example.com\n"
	nonCRDYAML := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: sneak\n"
	chartYAML := "apiVersion: v2\nname: app\nversion: 1.0.0\n"
	archiveWithCRD := buildTestChart(t, map[string]string{
		"app/Chart.yaml":          chartYAML,
		"app/crds/widgets.yaml":   crdYAML,
	})
	if err := ValidateChartArchive(archiveWithCRD); err == nil {
		t.Fatal("expected default ValidateChartArchive to reject CRDs")
	}
	if err := ValidateChartArchiveWithOptions(archiveWithCRD, ChartValidationOptions{AllowCRDs: true}); err != nil {
		t.Fatalf("expected AllowCRDs to accept valid CRD: %v", err)
	}
	smuggled := buildTestChart(t, map[string]string{
		"app/Chart.yaml":        chartYAML,
		"app/crds/sneak.yaml":   nonCRDYAML,
	})
	if err := ValidateChartArchiveWithOptions(smuggled, ChartValidationOptions{AllowCRDs: true}); err == nil {
		t.Fatal("expected AllowCRDs to reject non-CRD in crds/")
	}
	frozen, err := FrozenChartArchiveWithOptions(archiveWithCRD, "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n", nil, ChartValidationOptions{AllowCRDs: true})
	if err != nil {
		t.Fatalf("expected FrozenChartArchiveWithOptions to succeed: %v", err)
	}
	if !archiveContains(t, frozen, "frozen/crds/widgets.yaml") {
		t.Fatal("expected frozen archive to preserve crds/widgets.yaml")
	}
}

func buildTestChart(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func archiveContains(t *testing.T, archive []byte, target string) bool {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimPrefix(hdr.Name, "./") == target {
			return true
		}
	}
}
