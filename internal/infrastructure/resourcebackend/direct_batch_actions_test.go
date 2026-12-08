package resourcebackend

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

func TestBuildCronJobManualJobSetsAnnotationAndOwnerRef(t *testing.T) {
	cronJob := batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly-sync", Namespace: "team-a", UID: types.UID("cj-uid-1")},
		Spec: batchv1.CronJobSpec{
			JobTemplate: batchv1.JobTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "sync"}},
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "run", Image: "alpine:3.20"}}},
					},
				},
			},
		},
	}
	name, err := resolveBatchJobName(cronJob.Name, "manual", "", 1700000000)
	if err != nil {
		t.Fatalf("resolveBatchJobName error: %v", err)
	}
	job := buildCronJobManualJob(cronJob, name)
	if !strings.HasPrefix(job.Name, "nightly-sync-manual-") || !rfc1123LabelPattern.MatchString(job.Name) || job.Namespace != "team-a" {
		t.Fatalf("job identity = %s/%s", job.Namespace, job.Name)
	}
	if job.Annotations["cronjob.kubernetes.io/instantiate"] != "manual" {
		t.Fatalf("missing manual instantiate annotation: %+v", job.Annotations)
	}
	if len(job.OwnerReferences) != 1 || job.OwnerReferences[0].UID != types.UID("cj-uid-1") || job.OwnerReferences[0].Kind != "CronJob" {
		t.Fatalf("unexpected ownerReferences: %+v", job.OwnerReferences)
	}
	if _, err := resolveBatchJobName(cronJob.Name, "manual", "Invalid_Name!", 1700000000); err == nil {
		t.Fatal("expected invalid DNS label error")
	}
}

func TestBuildRerunJobStripsControllerLabelsAndSelector(t *testing.T) {
	backoff := int32(2)
	perIndex := int32(1)
	mode := batchv1.IndexedCompletion
	toggled := true
	source := batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "db-migrate",
			Namespace: "team-a",
			Labels: map[string]string{
				"app":                                "migrate",
				"controller-uid":                     "old-uid",
				"batch.kubernetes.io/job-name":       "db-migrate",
				"batch.kubernetes.io/controller-uid": "old-uid",
			},
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:         &backoff,
			BackoffLimitPerIndex: &perIndex,
			CompletionMode:       &mode,
			ManualSelector:       &toggled, Suspend: &toggled,
			PodFailurePolicy: &batchv1.PodFailurePolicy{Rules: []batchv1.PodFailurePolicyRule{{
				Action:      batchv1.PodFailurePolicyActionFailJob,
				OnExitCodes: &batchv1.PodFailurePolicyOnExitCodesRequirement{Operator: batchv1.PodFailurePolicyOnExitCodesOpIn, Values: []int32{42}},
			}}},
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"controller-uid": "old-uid"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app":                                "migrate",
						"controller-uid":                     "old-uid",
						"job-name":                           "db-migrate",
						"batch.kubernetes.io/controller-uid": "old-uid",
						"batch.kubernetes.io/job-name":       "db-migrate",
					},
				},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "migrate", Image: "app:v1"}}},
			},
		},
	}
	job := buildRerunJob(source, "db-migrate-rerun-1700000000")
	if job.Spec.Selector != nil || job.Spec.ManualSelector != nil || job.Spec.Suspend != nil {
		t.Fatalf("expected selection and suspension cleared: %+v", job.Spec)
	}
	if job.Spec.BackoffLimitPerIndex == nil || *job.Spec.BackoffLimitPerIndex != perIndex ||
		!reflect.DeepEqual(job.Spec.PodFailurePolicy, source.Spec.PodFailurePolicy) ||
		!reflect.DeepEqual(job.Spec.CompletionMode, source.Spec.CompletionMode) {
		t.Fatalf("execution policy changed: %+v", job.Spec)
	}
	if job.Annotations["soha.opensoha.dev/rerun-of"] != "db-migrate" {
		t.Fatalf("missing rerun-of annotation: %+v", job.Annotations)
	}
	for _, key := range []string{"controller-uid", "job-name", "batch.kubernetes.io/controller-uid", "batch.kubernetes.io/job-name"} {
		if _, exists := job.Labels[key]; exists {
			t.Fatalf("job label %s not stripped", key)
		}
		if _, exists := job.Spec.Template.Labels[key]; exists {
			t.Fatalf("template label %s not stripped", key)
		}
	}
	if job.Spec.Template.Labels["app"] != "migrate" || job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 2 {
		t.Fatalf("expected user labels and backoffLimit preserved: %+v", job.Spec)
	}
}

func TestDirectBatchJobErrorsMapKubernetesStatuses(t *testing.T) {
	resource := schema.GroupResource{Group: "batch", Resource: "jobs"}
	for _, tc := range []struct {
		name          string
		err, category error
	}{
		{"not found", apierrors.NewNotFound(resource, "job"), apperrors.ErrNotFound},
		{"already exists", apierrors.NewAlreadyExists(resource, "job"), apperrors.ErrConflict},
		{"conflict", apierrors.NewConflict(resource, "job", errors.New("stale")), apperrors.ErrConflict},
		{"forbidden", apierrors.NewForbidden(resource, "job", errors.New("forbidden")), apperrors.ErrAccessDenied},
		{"unauthorized", apierrors.NewUnauthorized("unauthorized"), apperrors.ErrAccessDenied},
		{"bad request", apierrors.NewBadRequest("bad request"), apperrors.ErrInvalidArgument},
		{"invalid", apierrors.NewInvalid(schema.GroupKind{Group: "batch", Kind: "Job"}, "job", nil), apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := batchJobAPIError(tc.err); !errors.Is(err, tc.category) || !errors.Is(err, tc.err) {
				t.Fatalf("mapped error = %v, want %v wrapping %v", err, tc.category, tc.err)
			}
		})
	}
}

func TestDirectGeneratedBatchJobNamesAreDistinctDNSLabels(t *testing.T) {
	for _, suffix := range []string{"rerun", "manual"} {
		t.Run(suffix, func(t *testing.T) {
			const timestamp int64 = 1_700_000_000_000_000_000
			base := strings.Repeat("workload.", 6) + "job"
			first, firstErr := resolveBatchJobName(base, suffix, "", timestamp)
			second, secondErr := resolveBatchJobName(base, suffix, "", timestamp)
			if firstErr != nil || secondErr != nil || first == second || !rfc1123LabelPattern.MatchString(first) || !rfc1123LabelPattern.MatchString(second) {
				t.Fatalf("generated job names = %q (%v), %q (%v)", first, firstErr, second, secondErr)
			}
		})
	}
}
