package resourcebackend

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"

	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var rfc1123LabelPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func (d *Direct) createDerivedBatchJob(ctx context.Context, clusterID, namespace, name, expectedUID, requestedJobName string, fromCronJob bool) (domainresource.JobDetailView, error) {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var (
		baseName string
		suffix   string
		makeJob  func(string) *batchv1.Job
	)
	if fromCronJob {
		cronJob, err := bundle.Typed.BatchV1().CronJobs(namespace).Get(queryCtx, name, metav1.GetOptions{})
		if err != nil {
			return domainresource.JobDetailView{}, batchJobAPIError(err)
		}
		if expectedUID != "" && string(cronJob.UID) != expectedUID {
			return domainresource.JobDetailView{}, fmt.Errorf("%w: CronJob UID changed since preview", apperrors.ErrConflict)
		}
		baseName, suffix = cronJob.Name, "manual"
		makeJob = func(targetName string) *batchv1.Job { return buildCronJobManualJob(*cronJob, targetName) }
	} else {
		sourceJob, err := bundle.Typed.BatchV1().Jobs(namespace).Get(queryCtx, name, metav1.GetOptions{})
		if err != nil {
			return domainresource.JobDetailView{}, batchJobAPIError(err)
		}
		if expectedUID != "" && string(sourceJob.UID) != expectedUID {
			return domainresource.JobDetailView{}, fmt.Errorf("%w: Job UID changed since preview", apperrors.ErrConflict)
		}
		baseName, suffix = sourceJob.Name, "rerun"
		makeJob = func(targetName string) *batchv1.Job { return buildRerunJob(*sourceJob, targetName) }
	}
	targetName, err := resolveBatchJobName(baseName, suffix, requestedJobName, time.Now().UnixNano())
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	created, err := bundle.Typed.BatchV1().Jobs(namespace).Create(queryCtx, makeJob(targetName), metav1.CreateOptions{})
	if err != nil {
		return domainresource.JobDetailView{}, batchJobAPIError(err)
	}
	return mapJobDetail(*created), nil
}

func (d *Direct) TriggerCronJob(ctx context.Context, clusterID, namespace, name, expectedUID, jobName string) (domainresource.JobDetailView, error) {
	return d.createDerivedBatchJob(ctx, clusterID, namespace, name, expectedUID, jobName, true)
}

func (d *Direct) RerunJob(ctx context.Context, clusterID, namespace, name, expectedUID, newJobName string) (domainresource.JobDetailView, error) {
	return d.createDerivedBatchJob(ctx, clusterID, namespace, name, expectedUID, newJobName, false)
}

func batchJobAPIError(err error) error {
	var category error
	switch {
	case apierrors.IsNotFound(err):
		category = apperrors.ErrNotFound
	case apierrors.IsAlreadyExists(err) || apierrors.IsConflict(err):
		category = apperrors.ErrConflict
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		category = apperrors.ErrAccessDenied
	case apierrors.IsBadRequest(err) || apierrors.IsInvalid(err):
		category = apperrors.ErrInvalidArgument
	default:
		return err
	}
	return fmt.Errorf("%w: %w", category, err)
}

func resolveBatchJobName(base, suffix, requested string, timestamp int64) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if !rfc1123LabelPattern.MatchString(requested) {
			return "", fmt.Errorf("%w: jobName must be a valid DNS label (<= 63 chars)", apperrors.ErrInvalidArgument)
		}
		return requested, nil
	}
	tail := "-" + suffix + "-" + strconv.FormatInt(timestamp, 36) + "-" + strings.ToLower(rand.Text()[:8])
	maxBase := 63 - len(tail)
	trimmed := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(base)), ".", "-")
	if len(trimmed) > maxBase {
		trimmed = trimmed[:maxBase]
	}
	trimmed = strings.TrimRight(trimmed, "-")
	if trimmed == "" {
		trimmed = "job"
	}
	return trimmed + tail, nil
}

func buildCronJobManualJob(cronJob batchv1.CronJob, jobName string) *batchv1.Job {
	annotations := maps.Clone(cronJob.Spec.JobTemplate.Annotations)
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations["cronjob.kubernetes.io/instantiate"] = "manual"
	controller := true
	blockOwnerDeletion := true
	spec := *cronJob.Spec.JobTemplate.Spec.DeepCopy()
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        jobName,
			Namespace:   cronJob.Namespace,
			Labels:      maps.Clone(cronJob.Spec.JobTemplate.Labels),
			Annotations: annotations,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion:         "batch/v1",
				Kind:               "CronJob",
				Name:               cronJob.Name,
				UID:                cronJob.UID,
				Controller:         &controller,
				BlockOwnerDeletion: &blockOwnerDeletion,
			}},
		},
		Spec: spec,
	}
}

func buildRerunJob(source batchv1.Job, newJobName string) *batchv1.Job {
	labels := cleanJobGeneratedLabels(source.Labels)
	annotations := maps.Clone(source.Annotations)
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations["soha.opensoha.dev/rerun-of"] = source.Name
	spec := *source.Spec.DeepCopy()
	spec.Selector = nil
	spec.ManualSelector = nil
	spec.Suspend = nil
	spec.Template.Labels = cleanJobGeneratedLabels(spec.Template.Labels)
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        newJobName,
			Namespace:   source.Namespace,
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: spec,
	}
}

func cleanJobGeneratedLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	cleaned := make(map[string]string, len(labels))
	for k, v := range labels {
		switch k {
		case "controller-uid", "batch.kubernetes.io/controller-uid", "job-name", "batch.kubernetes.io/job-name":
			continue
		default:
			cleaned[k] = v
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}
