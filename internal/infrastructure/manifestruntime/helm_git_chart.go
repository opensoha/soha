package manifestruntime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/helmrelease"
	domainapp "github.com/opensoha/soha/internal/domain/application"
)

// HelmGitChartFetcher checks out a Helm chart directory from a pinned Git
// commit via DeliveryGit's bare-repo reader and packages it into a deterministic
// .tgz archive without running hooks or symlink traversal.
type HelmGitChartFetcher struct {
	git          *DeliveryGit
	repositories GitRepositoryReader
}

func NewHelmGitChartFetcher(git *DeliveryGit, repositories GitRepositoryReader) *HelmGitChartFetcher {
	return &HelmGitChartFetcher{git: git, repositories: repositories}
}

func (f *HelmGitChartFetcher) FetchChartArchive(ctx context.Context, repositoryID, repositoryURL, refType, refValue, chartPath string) ([]byte, error) {
	if f == nil || f.git == nil {
		return nil, fmt.Errorf("helm Git chart fetcher is unavailable")
	}
	cleanChartPath := path.Clean(strings.TrimSpace(chartPath))
	if cleanChartPath == "" || path.IsAbs(cleanChartPath) || cleanChartPath == ".." || strings.HasPrefix(cleanChartPath, "../") || strings.ContainsAny(cleanChartPath, "\\\x00:") {
		return nil, fmt.Errorf("helm Git chartPath must be a clean relative path")
	}
	var repo domainapp.SourceRepository
	if f.repositories != nil {
		id := strings.TrimSpace(repositoryID)
		if id == "" {
			return nil, fmt.Errorf("helm Git repositoryId is required")
		}
		loaded, err := f.repositories.GetRepository(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("resolve Helm Git repository: %w", err)
		}
		if strings.TrimSpace(repositoryURL) != "" && strings.TrimSpace(loaded.URL) != strings.TrimSpace(repositoryURL) {
			return nil, fmt.Errorf("helm Git repository URL does not match configured source repository")
		}
		repo = loaded
	} else {
		repo = domainapp.SourceRepository{ID: repositoryID, URL: strings.TrimSpace(repositoryURL)}
	}
	if strings.TrimSpace(refType) == "" {
		refType = "branch"
	}
	var archive []byte
	err := f.git.withReader(ctx, repo, func(ctx context.Context, reader deliveryGitReader) error {
		commit, err := reader.fetch(ctx, repo.URL, refType, strings.TrimSpace(refValue))
		if err != nil {
			return err
		}
		treeRef := commit
		if cleanChartPath != "." {
			treeRef = commit + ":" + cleanChartPath
		}
		listing, err := reader.output(ctx, 2<<20, "ls-tree", "-r", "-z", treeRef)
		if err != nil {
			return fmt.Errorf("list Helm chart directory in Git repository: %w", err)
		}
		type chartEntry struct {
			rel string
			oid string
		}
		entries := make([]chartEntry, 0)
		for _, rec := range strings.Split(listing, "\x00") {
			if rec == "" {
				continue
			}
			metaPart, relPath, ok := strings.Cut(rec, "\t")
			if !ok {
				continue
			}
			fields := strings.Fields(metaPart)
			if len(fields) != 3 {
				continue
			}
			mode, objType, oid := fields[0], fields[1], fields[2]
			if mode == "120000" {
				return fmt.Errorf("helm Git chart directory must not contain symlinks")
			}
			if objType != "blob" {
				continue
			}
			rel := path.Clean(relPath)
			if rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "../") {
				return fmt.Errorf("helm Git chart entry %q is invalid", relPath)
			}
			entries = append(entries, chartEntry{rel: rel, oid: oid})
			if len(entries) > helmrelease.MaxChartFiles {
				return fmt.Errorf("helm Git chart exceeds %d files", helmrelease.MaxChartFiles)
			}
		}
		if len(entries) == 0 {
			return fmt.Errorf("helm Git chart directory contains no files")
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
		rootName := path.Base(cleanChartPath)
		if rootName == "." || rootName == "/" || rootName == "" {
			rootName = "chart"
		}
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		totalExpanded := int64(0)
		for _, entry := range entries {
			remaining := int(helmrelease.MaxChartExpandedBytes - totalExpanded)
			if remaining <= 0 {
				return fmt.Errorf("helm Git chart exceeds expanded size limit")
			}
			data, err := reader.output(ctx, remaining, "cat-file", "blob", entry.oid)
			if err != nil {
				return fmt.Errorf("read Helm chart file %q from Git: %w", entry.rel, err)
			}
			totalExpanded += int64(len(data))
			hdr := &tar.Header{
				Name:    rootName + "/" + entry.rel,
				Mode:    0o644,
				Size:    int64(len(data)),
				ModTime: time.Unix(0, 0),
			}
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if _, err := tw.Write([]byte(data)); err != nil {
				return err
			}
		}
		if err := tw.Close(); err != nil {
			return err
		}
		if err := gz.Close(); err != nil {
			return err
		}
		archive = buf.Bytes()
		return nil
	})
	return archive, err
}
