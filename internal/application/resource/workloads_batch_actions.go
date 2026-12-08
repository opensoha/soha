package resource

import (
	"context"
	"fmt"
	"strings"

	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type cronJobTriggerAgent interface {
	TriggerCronJob(context.Context, string, string, string, string) (domainresource.JobDetailView, error)
}

type directCronJobTrigger interface {
	TriggerCronJob(context.Context, string, string, string, string, string) (domainresource.JobDetailView, error)
}

type jobRerunAgent interface {
	RerunJob(context.Context, string, string, string, string) (domainresource.JobDetailView, error)
}

type directJobRerun interface {
	RerunJob(context.Context, string, string, string, string, string) (domainresource.JobDetailView, error)
}

func (w *Workloads) canCreateBatchJob(ctx context.Context, principal domainidentity.Principal, clusterID, namespace string) bool {
	_, decision, err := w.decide(ctx, principal, clusterID, namespace, "workloads", "Job", domainaccess.ActionCreate)
	return err == nil && decision.Allowed
}

func (w *Workloads) TriggerCronJob(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name, expectedUID, jobName string) (domainresource.JobDetailView, error) {
	if _, _, err := w.authorizeResourceGate(namedResourceReadContext(ctx, name), principal, clusterID, namespace, "workloads", "CronJob", domainaccess.ActionView); err != nil {
		return domainresource.JobDetailView{}, err
	}
	jobName = strings.TrimSpace(jobName)
	creationCtx := ctx
	if jobName != "" {
		creationCtx = namedResourceReadContext(ctx, jobName)
	}
	connection, decision, err := w.authorize(creationCtx, principal, clusterID, namespace, "Job", domainaccess.ActionCreate)
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	expectedUID = strings.TrimSpace(expectedUID)
	item, _, err := routeModeValue(connection, w.workloadAgentClient, func() (DirectWorkloads, error) { return w.direct, nil },
		func(a WorkloadAgent) (domainresource.JobDetailView, error) {
			triggerer, ok := a.(cronJobTriggerAgent)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: agent does not support CronJob manual trigger", apperrors.ErrUnsupportedOperation)
			}
			return triggerer.TriggerCronJob(ctx, namespace, name, expectedUID, jobName)
		},
		func(d DirectWorkloads) (domainresource.JobDetailView, error) {
			triggerer, ok := d.(directCronJobTrigger)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: direct backend does not support CronJob manual trigger", apperrors.ErrUnsupportedOperation)
			}
			return triggerer.TriggerCronJob(ctx, clusterID, namespace, name, expectedUID, jobName)
		})
	if err != nil {
		_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, "CronJob", name, "trigger", "failure", err.Error())
		return domainresource.JobDetailView{}, err
	}
	item.AllowedActions = stringifyActions(decision.AllowedActions)
	_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, "CronJob", name, "trigger", "success", fmt.Sprintf("triggered job %s", item.Name))
	w.recordOperation(ctx, principal, "platform.cronjob.trigger", connection.Summary.ID, namespace, "CronJob", name, fmt.Sprintf("triggered job %s", item.Name), map[string]any{"jobName": item.Name})
	return item, nil
}

func (w *Workloads) RerunJob(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name, expectedUID, newJobName string) (domainresource.JobDetailView, error) {
	if _, _, err := w.authorizeResourceGate(namedResourceReadContext(ctx, name), principal, clusterID, namespace, "workloads", "Job", domainaccess.ActionView); err != nil {
		return domainresource.JobDetailView{}, err
	}
	newJobName = strings.TrimSpace(newJobName)
	creationCtx := ctx
	if newJobName != "" {
		creationCtx = namedResourceReadContext(ctx, newJobName)
	}
	connection, decision, err := w.authorize(creationCtx, principal, clusterID, namespace, "Job", domainaccess.ActionCreate)
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	expectedUID = strings.TrimSpace(expectedUID)
	item, _, err := routeModeValue(connection, w.workloadAgentClient, func() (DirectWorkloads, error) { return w.direct, nil },
		func(a WorkloadAgent) (domainresource.JobDetailView, error) {
			runner, ok := a.(jobRerunAgent)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: agent does not support Job rerun", apperrors.ErrUnsupportedOperation)
			}
			return runner.RerunJob(ctx, namespace, name, expectedUID, newJobName)
		},
		func(d DirectWorkloads) (domainresource.JobDetailView, error) {
			runner, ok := d.(directJobRerun)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: direct backend does not support Job rerun", apperrors.ErrUnsupportedOperation)
			}
			return runner.RerunJob(ctx, clusterID, namespace, name, expectedUID, newJobName)
		})
	if err != nil {
		_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, "Job", name, "rerun", "failure", err.Error())
		return domainresource.JobDetailView{}, err
	}
	item.AllowedActions = stringifyActions(decision.AllowedActions)
	_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, "Job", name, "rerun", "success", fmt.Sprintf("rerun created job %s", item.Name))
	w.recordOperation(ctx, principal, "platform.job.rerun", connection.Summary.ID, namespace, "Job", name, fmt.Sprintf("rerun created job %s", item.Name), map[string]any{"jobName": item.Name})
	return item, nil
}
