package gitea

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGiteaSourceAdapterBrowseAndMetadata(t *testing.T) {
	commitSHA := "fedcba9876543210fedcba9876543210fedcba98"
	encoded := base64.StdEncoding.EncodeToString([]byte("hello gitea"))

	client := newGiteaSourceTestClient(t, commitSHA, encoded)
	ctx := t.Context()
	if err := client.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	repos, _, err := client.ListRepositories(ctx, "svc", "", 10)
	if err != nil || len(repos) != 1 || repos[0].ID != "202" {
		t.Fatalf("ListRepositories: %+v %v", repos, err)
	}
	branches, err := client.ListRepositoryBranches(ctx, "202", "main", 10)
	if err != nil || len(branches) != 1 || !branches[0].DefaultBranch {
		t.Fatalf("ListRepositoryBranches: %+v %v", branches, err)
	}
	tags, err := client.ListRepositoryTags(ctx, "202", "v2", 10)
	if err != nil || len(tags) != 1 || tags[0].CommitID != commitSHA {
		t.Fatalf("ListRepositoryTags: %+v %v", tags, err)
	}
	commits, err := client.ListRepositoryCommits(ctx, "202", "main", "release", 1, 10)
	if err != nil || len(commits.Items) != 1 || commits.Items[0].Title != "chore: release" {
		t.Fatalf("ListRepositoryCommits: %+v %v", commits, err)
	}
	file, err := client.GetRepositoryFile(ctx, "202", "main", "config.yaml")
	if err != nil || file.Content != encoded {
		t.Fatalf("GetRepositoryFile: %+v %v", file, err)
	}
	raw, err := client.ReadRepositoryFile(ctx, "202", commitSHA, "config.yaml", 1024)
	if err != nil || string(raw) != "hello gitea" {
		t.Fatalf("ReadRepositoryFile: %q %v", string(raw), err)
	}
	resolved, err := client.ResolveRepositoryRef(ctx, "202", "tag", "v2.0.0")
	if err != nil || resolved != commitSHA {
		t.Fatalf("ResolveRepositoryRef: %q %v", resolved, err)
	}
}

func newGiteaSourceTestClient(t *testing.T, commitSHA, encoded string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "token gt-token" {
			t.Errorf("unexpected auth header: %q", got)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/user":
			_, _ = fmt.Fprint(w, `{"id":7}`)
		case "/api/v1/repos/search":
			_, _ = fmt.Fprint(w, `{"data":[{"id":202,"name":"svc","full_name":"team/svc","default_branch":"main","html_url":"https://gitea.example/team/svc","clone_url":"https://gitea.example/team/svc.git","ssh_url":"git@gitea.example:team/svc.git","archived":false,"owner":{"login":"team"}}]}`)
		case "/api/v1/repositories/202", "/api/v1/repos/team/svc":
			_, _ = fmt.Fprint(w, `{"id":202,"name":"svc","full_name":"team/svc","default_branch":"main","clone_url":"https://gitea.example/team/svc.git","ssh_url":"git@gitea.example:team/svc.git"}`)
		case "/api/v1/repos/team/svc/branches":
			_, _ = fmt.Fprintf(w, `[{"name":"main","commit":{"id":"%s"}}]`, commitSHA)
		case "/api/v1/repos/team/svc/tags":
			_, _ = fmt.Fprintf(w, `[{"name":"v2.0.0","commit":{"sha":"%s"}}]`, commitSHA)
		case "/api/v1/repos/team/svc/commits":
			_, _ = fmt.Fprintf(w, `[{"sha":"%s","html_url":"https://gitea.example/team/svc/commit/%s","commit":{"message":"chore: release","author":{"name":"Bob","email":"bob@example.com","date":"2026-01-02T00:00:00Z"},"committer":{"date":"2026-01-02T00:00:00Z"}}}]`, commitSHA, commitSHA)
		case "/api/v1/repos/team/svc/contents/config.yaml":
			_, _ = fmt.Fprintf(w, `{"encoding":"base64","size":11,"path":"config.yaml","sha":"blob2","content":"%s"}`, encoded)
		case "/api/v1/repos/team/svc/raw/" + commitSHA + "/config.yaml":
			_, _ = fmt.Fprint(w, "hello gitea")
		case "/api/v1/repos/team/svc/tags/v2.0.0":
			_, _ = fmt.Fprintf(w, `{"name":"v2.0.0","commit":{"sha":"%s"}}`, commitSHA)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return NewWithOptions(Options{Enabled: true, BaseURL: server.URL, Token: "gt-token"})
}
