package kubernetes

import (
	"reflect"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

func TestAgentTriggerCronJobAndRerunJobEnforceExpectedUID(t *testing.T) {
	cronJob := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "team", UID: types.UID("cj-1")},
		Spec: batchv1.CronJobSpec{
			JobTemplate: batchv1.JobTemplateSpec{
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "run", Image: "busybox"}}},
					},
				},
			},
		},
	}
	sourceJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "migrate", Namespace: "team", UID: types.UID("job-1")},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "migrate", "controller-uid": "job-1", "job-name": "migrate"}},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "run", Image: "busybox"}}},
			},
		},
	}
	client := &Client{typed: fake.NewSimpleClientset(cronJob, sourceJob)}

	if _, err := client.TriggerCronJob(t.Context(), "team", "nightly", "wrong-uid", "manual-run"); !apierrors.IsConflict(err) {
		t.Fatalf("TriggerCronJob mismatch UID error = %v, want conflict", err)
	}
	triggered, err := client.TriggerCronJob(t.Context(), "team", "nightly", "cj-1", "manual-run")
	if err != nil || triggered.Name != "manual-run" {
		t.Fatalf("TriggerCronJob = %+v, err=%v", triggered, err)
	}

	if _, err := client.RerunJob(t.Context(), "team", "migrate", "wrong-uid", "migrate-2"); !apierrors.IsConflict(err) {
		t.Fatalf("RerunJob mismatch UID error = %v, want conflict", err)
	}
	rerun, err := client.RerunJob(t.Context(), "team", "migrate", "job-1", "migrate-2")
	if err != nil || rerun.Name != "migrate-2" {
		t.Fatalf("RerunJob = %+v, err=%v", rerun, err)
	}
	createdJob, err := client.typed.BatchV1().Jobs("team").Get(t.Context(), "migrate-2", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get rerun job: %v", err)
	}
	if _, leaked := createdJob.Spec.Template.Labels["controller-uid"]; leaked {
		t.Fatal("controller-uid label leaked into rerun Job")
	}
}

func TestAgentRerunJobPreservesPolicyAndGeneratesDistinctNames(t *testing.T) {
	base := strings.Repeat("workload.", 6) + "job"
	perIndex, maxFailed := int32(2), int32(1)
	completionMode := batchv1.IndexedCompletion
	toggled := true
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: base, Namespace: "team"},
		Spec: batchv1.JobSpec{
			BackoffLimitPerIndex: &perIndex, MaxFailedIndexes: &maxFailed, CompletionMode: &completionMode,
			Selector:       &metav1.LabelSelector{MatchLabels: map[string]string{"controller-uid": "old"}},
			ManualSelector: &toggled, Suspend: &toggled,
			PodFailurePolicy: &batchv1.PodFailurePolicy{Rules: []batchv1.PodFailurePolicyRule{{
				Action:      batchv1.PodFailurePolicyActionFailJob,
				OnExitCodes: &batchv1.PodFailurePolicyOnExitCodesRequirement{Operator: batchv1.PodFailurePolicyOnExitCodesOpIn, Values: []int32{42}},
			}}},
		},
	}
	client := &Client{typed: fake.NewSimpleClientset(job)}
	names := map[string]bool{}
	for range 2 {
		view, err := client.RerunJob(t.Context(), "team", base, "", "")
		if err != nil || names[view.Name] || !agentRFC1123LabelPattern.MatchString(view.Name) {
			t.Fatalf("unnamed rerun name = %q, err = %v, previous names = %v", view.Name, err, names)
		}
		names[view.Name] = true
		created, err := client.typed.BatchV1().Jobs("team").Get(t.Context(), view.Name, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		want := *job.Spec.DeepCopy()
		want.Selector, want.ManualSelector, want.Suspend = nil, nil, nil
		if !reflect.DeepEqual(created.Spec, want) {
			t.Fatalf("rerun spec = %+v, want %+v", created.Spec, want)
		}
	}
}
