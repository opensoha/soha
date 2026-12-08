package kubernetes

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"

	domainresource "github.com/opensoha/soha/agent/internal/domain/resource"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var agentRFC1123LabelPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func (c *Client) TriggerCronJob(ctx context.Context, namespace, name, expectedUID, jobName string) (domainresource.JobDetailView, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cronJob, err := c.typed.BatchV1().CronJobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	if expectedUID != "" && string(cronJob.UID) != expectedUID {
		return domainresource.JobDetailView{}, apierrors.NewConflict(schema.GroupResource{Group: "batch", Resource: "cronjobs"}, name, fmt.Errorf("CronJob UID changed since preview"))
	}
	targetName, err := resolveAgentBatchJobName(cronJob.Name, "manual", jobName, time.Now().UnixNano())
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	annotations := maps.Clone(cronJob.Spec.JobTemplate.Annotations)
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations["cronjob.kubernetes.io/instantiate"] = "manual"
	controller := true
	blockOwnerDeletion := true
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        targetName,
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
		Spec: *cronJob.Spec.JobTemplate.Spec.DeepCopy(),
	}
	created, err := c.typed.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	return mapJobDetail(*created), nil
}

func (c *Client) RerunJob(ctx context.Context, namespace, name, expectedUID, newJobName string) (domainresource.JobDetailView, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	source, err := c.typed.BatchV1().Jobs(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	if expectedUID != "" && string(source.UID) != expectedUID {
		return domainresource.JobDetailView{}, apierrors.NewConflict(schema.GroupResource{Group: "batch", Resource: "jobs"}, name, fmt.Errorf("Job UID changed since preview"))
	}
	targetName, err := resolveAgentBatchJobName(source.Name, "rerun", newJobName, time.Now().UnixNano())
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	annotations := maps.Clone(source.Annotations)
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations["soha.opensoha.dev/rerun-of"] = source.Name
	spec := *source.Spec.DeepCopy()
	spec.Selector = nil
	spec.ManualSelector = nil
	spec.Suspend = nil
	spec.Template.Labels = cleanAgentJobGeneratedLabels(spec.Template.Labels)
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        targetName,
			Namespace:   source.Namespace,
			Labels:      cleanAgentJobGeneratedLabels(source.Labels),
			Annotations: annotations,
		},
		Spec: spec,
	}
	created, err := c.typed.BatchV1().Jobs(namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	return mapJobDetail(*created), nil
}

func resolveAgentBatchJobName(base, suffix, requested string, timestamp int64) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if !agentRFC1123LabelPattern.MatchString(requested) {
			return "", apierrors.NewBadRequest("jobName must be a valid DNS label (<= 63 chars)")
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

func cleanAgentJobGeneratedLabels(labels map[string]string) map[string]string {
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
