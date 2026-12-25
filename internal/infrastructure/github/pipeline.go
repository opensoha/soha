package github

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"reflect"
	"strconv"
	"strings"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var _ domainbuild.PipelineProvider = (*Client)(nil)

type workflowRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayTitle string `json:"display_title"`
	Event        string `json:"event"`
	HeadSHA      string `json:"head_sha"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HTMLURL      string `json:"html_url"`
}

type workflowJob struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func (r workflowRun) mappedStatus() string {
	if strings.EqualFold(r.Status, "completed") {
		switch strings.ToLower(r.Conclusion) {
		case "success":
			return "success"
		case "cancelled", "canceled":
			return "canceled"
		default:
			return "failed"
		}
	}
	if r.Status == "" {
		return "unknown"
	}
	return strings.ToLower(r.Status)
}

func (r workflowRun) toRun() sohaapi.ExternalPipelineRun {
	return sohaapi.ExternalPipelineRun{
		RunID:          strconv.FormatInt(r.ID, 10),
		PipelineCommit: r.HeadSHA,
		Status:         r.mappedStatus(),
		URL:            r.HTMLURL,
	}
}

func (r workflowRun) matchesTask(taskID string) bool {
	return taskID != "" && (strings.Contains(r.Name, taskID) || strings.Contains(r.DisplayTitle, taskID))
}

func (c *Client) ResolvePipelineTag(ctx context.Context, project, tag string) (string, error) {
	owner, repo, _, err := c.resolveRepoFullName(ctx, project, false)
	if err != nil {
		return "", err
	}
	commit, err := c.ResolveRepositoryRef(ctx, owner+"/"+repo, "tag", tag)
	if err != nil {
		return "", err
	}
	if len(commit) != 40 {
		return "", fmt.Errorf("%w: invalid CI definition commit", apperrors.ErrInvalidArgument)
	}
	if _, err := hex.DecodeString(commit); err != nil {
		return "", fmt.Errorf("%w: invalid CI definition commit", apperrors.ErrInvalidArgument)
	}
	protected, err := c.isTagProtected(ctx, owner, repo, tag)
	if err != nil {
		return "", err
	}
	if !protected {
		return "", fmt.Errorf("%w: CI definition requires a protected GitHub tag", apperrors.ErrInvalidArgument)
	}
	return strings.ToLower(commit), nil
}

func (c *Client) isTagProtected(ctx context.Context, owner, repo, tag string) (bool, error) {
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	if protected, err := c.matchesLegacyTagProtection(ctx, base, tag); err != nil || protected {
		return protected, err
	}

	data, _, err := c.readBounded(ctx, base+"/rulesets", url.Values{"includes_parents": {"true"}}, "", 512<<10)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) {
			return false, nil
		}
		return false, err
	}
	var rulesets []struct {
		Target      string `json:"target"`
		Enforcement string `json:"enforcement"`
		Conditions  struct {
			RefName struct {
				Include []string `json:"include"`
				Exclude []string `json:"exclude"`
			} `json:"ref_name"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(data, &rulesets); err != nil {
		return false, fmt.Errorf("%w: invalid github rulesets response", apperrors.ErrClusterUnready)
	}
	refName := "refs/tags/" + tag
	for _, rs := range rulesets {
		if !strings.EqualFold(rs.Target, "tag") || !strings.EqualFold(rs.Enforcement, "active") {
			continue
		}
		excluded := false
		for _, pattern := range rs.Conditions.RefName.Exclude {
			if matchRulesetRef(pattern, refName) {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		for _, pattern := range rs.Conditions.RefName.Include {
			if matchRulesetRef(pattern, refName) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (c *Client) matchesLegacyTagProtection(ctx context.Context, base, tag string) (bool, error) {
	data, _, err := c.readBounded(ctx, base+"/tags/protection", nil, "", 256<<10)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) {
			return false, nil
		}
		return false, err
	}
	var protections []struct {
		Pattern string `json:"pattern"`
	}
	if json.Unmarshal(data, &protections) != nil {
		return false, nil
	}
	for _, item := range protections {
		if item.Pattern == "" {
			continue
		}
		if matched, err := path.Match(item.Pattern, tag); err == nil && matched {
			return true, nil
		}
	}
	return false, nil
}

func matchRulesetRef(pattern, fullRef string) bool {
	if pattern == "~ALL" {
		return true
	}
	matched, err := path.Match(pattern, fullRef)
	return err == nil && matched
}

func (c *Client) StartPipeline(ctx context.Context, request domainbuild.PipelineRequest) (sohaapi.ExternalPipelineRun, error) {
	workflowFile := strings.TrimSpace(request.Spec.Configuration.WorkflowFile)
	if workflowFile == "" {
		return sohaapi.ExternalPipelineRun{Status: "invalid_request", StopConfirmed: true}, fmt.Errorf("%w: workflowFile is required for GitHub Actions", apperrors.ErrInvalidArgument)
	}
	commit, err := c.ResolvePipelineTag(ctx, request.Spec.ProviderProjectID, request.Spec.Configuration.PipelineTag)
	if err != nil || commit != request.Spec.PipelineCommit {
		return sohaapi.ExternalPipelineRun{Status: "definition_changed", StopConfirmed: true}, fmt.Errorf("%w: frozen CI definition is unavailable or changed", apperrors.ErrConflict)
	}
	owner, repo, _, err := c.resolveRepoFullName(ctx, request.Spec.ProviderProjectID, false)
	if err != nil {
		return sohaapi.ExternalPipelineRun{Status: "invalid_request", StopConfirmed: true}, err
	}
	inputs := map[string]string{
		"soha_task_id":         request.TaskID,
		"soha_source_commit":   request.Spec.SourceCommit,
		"soha_pipeline_commit": request.Spec.PipelineCommit,
		"soha_image":           request.Image,
	}
	if value := request.Variables["SOHA_BUILD_ARGS_JSON"]; value != "" {
		inputs["soha_build_args_json"] = value
	}
	if value := request.Variables["SOHA_VARIABLES_JSON"]; value != "" {
		inputs["soha_variables_json"] = value
	}
	payload := map[string]any{"ref": request.Spec.Configuration.PipelineTag, "inputs": inputs}
	dispatchPath := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions/workflows/" + url.PathEscape(workflowFile) + "/dispatches"
	if _, status, err := c.writeJSON(ctx, "POST", dispatchPath, payload); err != nil {
		return sohaapi.ExternalPipelineRun{
			Status:        "dispatch_unknown",
			StopConfirmed: status == 400 || status == 401 || status == 403 || status == 404 || status == 405 || status == 422,
		}, err
	}
	if found, findErr := c.FindPipeline(ctx, request); findErr == nil && found.RunID != "" {
		return found, nil
	}
	return sohaapi.ExternalPipelineRun{Status: "queued", PipelineCommit: request.Spec.PipelineCommit, StopConfirmed: false}, nil
}

func (c *Client) FindPipeline(ctx context.Context, request domainbuild.PipelineRequest) (sohaapi.ExternalPipelineRun, error) {
	workflowFile := strings.TrimSpace(request.Spec.Configuration.WorkflowFile)
	owner, repo, _, err := c.resolveRepoFullName(ctx, request.Spec.ProviderProjectID, false)
	if err != nil {
		return sohaapi.ExternalPipelineRun{}, err
	}
	params := url.Values{"event": {"workflow_dispatch"}, "per_page": {"100"}}
	data, _, err := c.readBounded(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/actions/workflows/"+url.PathEscape(workflowFile)+"/runs", params, "", 1<<20)
	if err != nil {
		return sohaapi.ExternalPipelineRun{}, err
	}
	var list struct {
		WorkflowRuns []workflowRun `json:"workflow_runs"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return sohaapi.ExternalPipelineRun{}, fmt.Errorf("%w: invalid github workflow run list", apperrors.ErrClusterUnready)
	}
	var matches []workflowRun
	for _, run := range list.WorkflowRuns {
		if run.ID > 0 && strings.EqualFold(run.HeadSHA, request.Spec.PipelineCommit) && run.matchesTask(request.TaskID) {
			matches = append(matches, run)
		}
	}
	switch len(matches) {
	case 0:
		return sohaapi.ExternalPipelineRun{Status: "dispatch_unknown"}, nil
	case 1:
		return matches[0].toRun(), nil
	default:
		result := sohaapi.ExternalPipelineRun{Status: "duplicate_runs", StopConfirmed: true}
		for _, match := range matches {
			inspection, inspectErr := c.InspectPipeline(ctx, request, strconv.FormatInt(match.ID, 10), true)
			if inspectErr != nil {
				return sohaapi.ExternalPipelineRun{Status: "duplicate_runs"}, inspectErr
			}
			result.StopConfirmed = result.StopConfirmed && inspection.Run.StopConfirmed
		}
		return result, nil
	}
}

func (c *Client) readRunAndJobs(ctx context.Context, owner, repo, id string) (workflowRun, []workflowJob, error) {
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions/runs/" + url.PathEscape(id)
	runData, _, err := c.readBounded(ctx, base, nil, "", 256<<10)
	if err != nil {
		return workflowRun{}, nil, err
	}
	var run workflowRun
	if err := json.Unmarshal(runData, &run); err != nil || strconv.FormatInt(run.ID, 10) != id {
		return workflowRun{}, nil, fmt.Errorf("%w: invalid github workflow run identity", apperrors.ErrConflict)
	}
	jobsData, _, err := c.readBounded(ctx, base+"/jobs", url.Values{"per_page": {"100"}}, "", 1<<20)
	if err != nil {
		return workflowRun{}, nil, err
	}
	var jobsResp struct {
		Jobs []workflowJob `json:"jobs"`
	}
	if err := json.Unmarshal(jobsData, &jobsResp); err != nil {
		return workflowRun{}, nil, fmt.Errorf("%w: invalid github workflow jobs list", apperrors.ErrClusterUnready)
	}
	return run, jobsResp.Jobs, nil
}

func runAndJobsStopped(run workflowRun, jobs []workflowJob) bool {
	if !strings.EqualFold(run.Status, "completed") {
		return false
	}
	for _, job := range jobs {
		if !strings.EqualFold(job.Status, "completed") {
			return false
		}
	}
	return true
}

func (c *Client) InspectPipeline(ctx context.Context, request domainbuild.PipelineRequest, id string, stop bool) (domainbuild.PipelineInspection, error) {
	result := domainbuild.PipelineInspection{Run: sohaapi.ExternalPipelineRun{RunID: id, Status: "unknown"}}
	owner, repo, _, err := c.resolveRepoFullName(ctx, request.Spec.ProviderProjectID, false)
	if err != nil {
		return result, err
	}
	run, jobs, err := c.readRunAndJobs(ctx, owner, repo, id)
	if err != nil {
		return result, err
	}
	result.Run = run.toRun()
	var identityErr error
	if !strings.EqualFold(run.Event, "workflow_dispatch") || !strings.EqualFold(run.HeadSHA, request.Spec.PipelineCommit) || !run.matchesTask(request.TaskID) {
		identityErr = fmt.Errorf("%w: GitHub Actions run differs from its frozen identity", apperrors.ErrConflict)
		result.Run.Status, stop = "identity_mismatch", true
	}
	if runAndJobsStopped(run, jobs) {
		confirmedRun, confirmedJobs, err := c.readRunAndJobs(ctx, owner, repo, id)
		if err != nil {
			return result, err
		}
		result.Run = confirmedRun.toRun()
		if identityErr != nil {
			result.Run.Status = "identity_mismatch"
		}
		result.Run.StopConfirmed = runAndJobsStopped(confirmedRun, confirmedJobs) && reflect.DeepEqual(jobs, confirmedJobs) && confirmedRun.Status == run.Status && confirmedRun.Conclusion == run.Conclusion
		jobs = confirmedJobs
	}
	if stop && !result.Run.StopConfirmed {
		cancelPath := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions/runs/" + url.PathEscape(id) + "/cancel"
		_, _, cancelErr := c.writeJSON(ctx, "POST", cancelPath, nil)
		return result, cancelErr
	}
	if identityErr != nil {
		return result, identityErr
	}
	if stop || !result.Run.StopConfirmed || result.Run.Status != "success" {
		return result, nil
	}
	return c.readPipelineArtifact(ctx, owner, repo, request, result, jobs)
}

func (c *Client) readPipelineArtifact(ctx context.Context, owner, repo string, request domainbuild.PipelineRequest, result domainbuild.PipelineInspection, jobs []workflowJob) (domainbuild.PipelineInspection, error) {
	var selected workflowJob
	for _, job := range jobs {
		if job.Name == request.Spec.Configuration.ArtifactJob && job.ID > selected.ID {
			selected = job
		}
	}
	if selected.ID == 0 || !strings.EqualFold(selected.Conclusion, "success") {
		return result, fmt.Errorf("%w: successful GitHub Actions artifact job is missing", apperrors.ErrConflict)
	}
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions"
	data, _, err := c.readBounded(ctx, base+"/runs/"+url.PathEscape(result.Run.RunID)+"/artifacts", url.Values{"per_page": {"100"}}, "", 512<<10)
	if err != nil {
		return result, err
	}
	var artifacts struct {
		Artifacts []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(data, &artifacts); err != nil {
		return result, fmt.Errorf("%w: invalid github artifacts list", apperrors.ErrClusterUnready)
	}
	var artifactID int64
	for _, artifact := range artifacts.Artifacts {
		if (artifact.Name == "soha-artifact" || artifact.Name == "soha-artifact.json") && artifact.ID > artifactID {
			artifactID = artifact.ID
		}
	}
	if artifactID == 0 {
		return result, fmt.Errorf("%w: GitHub Actions artifact soha-artifact.json is missing", apperrors.ErrConflict)
	}
	raw, _, err := c.readBoundedRedirect(ctx, base+"/artifacts/"+strconv.FormatInt(artifactID, 10)+"/zip", nil, "application/vnd.github+json", 1<<20)
	if err != nil {
		return result, err
	}
	reportBytes, err := extractArtifactReport(raw)
	if err != nil {
		return result, err
	}
	jobID := strconv.FormatInt(selected.ID, 10)
	report, err := validatePipelineArtifact(reportBytes, request, result.Run.RunID, jobID)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(reportBytes)
	result.Run.ArtifactDigest = "sha256:" + hex.EncodeToString(sum[:])
	result.Run.ArtifactJobID = jobID
	result.Artifact = reportBytes
	result.ImageDigest = report.ImageDigest
	return result, nil
}

func extractArtifactReport(raw []byte) ([]byte, error) {
	if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04 {
		reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid github artifact archive", apperrors.ErrConflict)
		}
		for _, file := range reader.File {
			if path.Base(file.Name) != "soha-artifact.json" {
				continue
			}
			rc, err := file.Open()
			if err != nil {
				return nil, fmt.Errorf("%w: cannot open soha-artifact.json", apperrors.ErrConflict)
			}
			data, readErr := io.ReadAll(io.LimitReader(rc, (64<<10)+1))
			_ = rc.Close()
			if readErr != nil || len(data) > 64<<10 {
				return nil, fmt.Errorf("%w: invalid or oversized soha-artifact.json", apperrors.ErrConflict)
			}
			return data, nil
		}
		return nil, fmt.Errorf("%w: soha-artifact.json not found in archive", apperrors.ErrConflict)
	}
	if len(raw) > 64<<10 {
		return nil, fmt.Errorf("%w: oversized soha-artifact.json", apperrors.ErrConflict)
	}
	return raw, nil
}

func validatePipelineArtifact(data []byte, request domainbuild.PipelineRequest, runID, jobID string) (sohaapi.ExternalPipelineArtifactReport, error) {
	var report sohaapi.ExternalPipelineArtifactReport
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&report) != nil || decoder.Decode(new(any)) != io.EOF {
		return report, fmt.Errorf("%w: invalid CI artifact report", apperrors.ErrConflict)
	}
	if report.Version != 1 || report.TaskID != request.TaskID || report.PipelineID != runID || report.JobID != jobID || report.SourceCommit != request.Spec.SourceCommit || report.PipelineCommit != request.Spec.PipelineCommit || report.Image != request.Image {
		return report, fmt.Errorf("%w: CI artifact does not match the frozen task", apperrors.ErrConflict)
	}
	if len(report.ImageDigest) != 71 || report.ImageDigest[:7] != "sha256:" {
		return report, fmt.Errorf("%w: CI image requires a SHA-256 digest", apperrors.ErrConflict)
	}
	if _, err := hex.DecodeString(report.ImageDigest[7:]); err != nil {
		return report, fmt.Errorf("%w: invalid CI image digest", apperrors.ErrConflict)
	}
	return report, nil
}
