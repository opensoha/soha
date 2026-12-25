package github

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubSourceAdapterBrowseAndMetadata(t *testing.T) {
	commitSHA := "0123456789abcdef0123456789abcdef01234567"
	encoded := base64.StdEncoding.EncodeToString([]byte("hello github"))
	client := newGitHubSourceTestClient(t, commitSHA, encoded)

	ctx := t.Context()
	if err := client.TestConnection(ctx); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	repos, next, err := client.ListRepositories(ctx, "demo", "", 20)
	if err != nil || len(repos) != 1 || repos[0].ID != "101" || next != "2" {
		t.Fatalf("ListRepositories: repos=%+v next=%q err=%v", repos, next, err)
	}
	branches, err := client.ListRepositoryBranches(ctx, "101", "main", 10)
	if err != nil || len(branches) != 1 || !branches[0].DefaultBranch {
		t.Fatalf("ListRepositoryBranches: %+v %v", branches, err)
	}
	tags, err := client.ListRepositoryTags(ctx, "101", "v1", 10)
	if err != nil || len(tags) != 1 || tags[0].CommitID != commitSHA {
		t.Fatalf("ListRepositoryTags: %+v %v", tags, err)
	}
	commits, err := client.ListRepositoryCommits(ctx, "101", "main", "initial", 1, 10)
	if err != nil || len(commits.Items) != 1 || commits.Items[0].Title != "feat: initial" || commits.HasMore {
		t.Fatalf("ListRepositoryCommits: %+v %v", commits, err)
	}
	t.Run("metadata", func(t *testing.T) {
		assertGitHubSourceMetadata(t, client, commitSHA, encoded)
	})
}

func assertGitHubSourceMetadata(t *testing.T, client *Client, commitSHA, encoded string) {
	t.Helper()
	ctx := t.Context()
	file, err := client.GetRepositoryFile(ctx, "101", "main", "README.md")
	if err != nil || file.Content != encoded {
		t.Fatalf("GetRepositoryFile: %+v %v", file, err)
	}
	resolved, err := client.ResolveRepositoryRef(ctx, "101", "tag", "v1.0.0")
	if err != nil || resolved != commitSHA {
		t.Fatalf("ResolveRepositoryRef annotated tag: %q %v", resolved, err)
	}
	raw, err := client.ReadRepositoryFile(ctx, "101", commitSHA, "README.md", 1024)
	if err != nil || string(raw) != "hello github" {
		t.Fatalf("ReadRepositoryFile: %q %v", string(raw), err)
	}
	urls, err := client.RepositoryCloneURLs(ctx, "101")
	if err != nil || len(urls) != 2 || urls[0] != "https://github.com/acme/demo-api.git" {
		t.Fatalf("RepositoryCloneURLs: %+v %v", urls, err)
	}
}

func newGitHubSourceTestClient(t *testing.T, commitSHA, encoded string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer gh-token" {
			t.Errorf("unexpected auth header: %q", got)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = fmt.Fprint(w, `{"id":1}`)
		case "/orgs/acme/repos":
			w.Header().Set("Link", `<https://api.github.com/orgs/acme/repos?page=2>; rel="next"`)
			_, _ = fmt.Fprint(w, `[{"id":101,"name":"demo-api","full_name":"acme/demo-api","default_branch":"main","html_url":"https://github.com/acme/demo-api","clone_url":"https://github.com/acme/demo-api.git","ssh_url":"git@github.com:acme/demo-api.git","archived":false,"owner":{"login":"acme"}}]`)
		case "/repositories/101":
			_, _ = fmt.Fprint(w, `{"id":101,"name":"demo-api","full_name":"acme/demo-api","default_branch":"main","clone_url":"https://github.com/acme/demo-api.git","ssh_url":"git@github.com:acme/demo-api.git"}`)
		case "/repos/acme/demo-api":
			_, _ = fmt.Fprint(w, `{"id":101,"name":"demo-api","full_name":"acme/demo-api","default_branch":"main","clone_url":"https://github.com/acme/demo-api.git","ssh_url":"git@github.com:acme/demo-api.git"}`)
		case "/repos/acme/demo-api/branches":
			_, _ = fmt.Fprintf(w, `[{"name":"main","protected":true,"commit":{"sha":"%s"}},{"name":"dev","protected":false,"commit":{"sha":"%s"}}]`, commitSHA, commitSHA)
		case "/repos/acme/demo-api/tags":
			_, _ = fmt.Fprintf(w, `[{"name":"v1.0.0","commit":{"sha":"%s"}}]`, commitSHA)
		case "/repos/acme/demo-api/commits":
			_, _ = fmt.Fprintf(w, `[{"sha":"%s","html_url":"https://github.com/acme/demo-api/commit/%s","commit":{"message":"feat: initial\n\ndetails","author":{"name":"Alice","email":"alice@example.com","date":"2026-01-01T00:00:00Z"},"committer":{"date":"2026-01-01T00:00:00Z"}}}]`, commitSHA, commitSHA)
		case "/repos/acme/demo-api/contents/README.md":
			if r.Header.Get("Accept") == "application/vnd.github.raw+json" {
				_, _ = fmt.Fprint(w, "hello github")
				return
			}
			_, _ = fmt.Fprintf(w, `{"type":"file","encoding":"base64","size":12,"path":"README.md","sha":"blob1","content":"%s\n"}`, encoded)
		case "/repos/acme/demo-api/git/ref/tags/v1.0.0":
			_, _ = fmt.Fprintf(w, `{"object":{"type":"tag","sha":"tagobj1"}}`)
		case "/repos/acme/demo-api/git/tags/tagobj1":
			_, _ = fmt.Fprintf(w, `{"object":{"sha":"%s"}}`, commitSHA)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return NewWithOptions(Options{Enabled: true, BaseURL: server.URL, Token: "gh-token", Org: "acme"})
}
