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

func (w *Workloads) executeBatchJobCreation(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name, expectedUID, requestedJobName string, fromCronJob bool) (domainresource.JobDetailView, error) {
	sourceKind, auditAction, operationAction, successPrefix := "Job", "rerun", "platform.job.rerun", "rerun created job"
	if fromCronJob {
		sourceKind, auditAction, operationAction, successPrefix = "CronJob", "trigger", "platform.cronjob.trigger", "triggered job"
	}
	if _, _, err := w.authorizeResourceGate(namedResourceReadContext(ctx, name), principal, clusterID, namespace, "workloads", sourceKind, domainaccess.ActionView); err != nil {
		return domainresource.JobDetailView{}, err
	}
	requestedJobName = strings.TrimSpace(requestedJobName)
	creationCtx := ctx
	if requestedJobName != "" {
		creationCtx = namedResourceReadContext(ctx, requestedJobName)
	}
	connection, decision, err := w.authorize(creationCtx, principal, clusterID, namespace, "Job", domainaccess.ActionCreate)
	if err != nil {
		return domainresource.JobDetailView{}, err
	}
	expectedUID = strings.TrimSpace(expectedUID)
	item, _, err := routeModeValue(connection, w.workloadAgentClient, func() (DirectWorkloads, error) { return w.direct, nil },
		func(a WorkloadAgent) (domainresource.JobDetailView, error) {
			if fromCronJob {
				triggerer, ok := a.(cronJobTriggerAgent)
				if !ok {
					return domainresource.JobDetailView{}, fmt.Errorf("%w: agent does not support CronJob manual trigger", apperrors.ErrUnsupportedOperation)
				}
				return triggerer.TriggerCronJob(ctx, namespace, name, expectedUID, requestedJobName)
			}
			runner, ok := a.(jobRerunAgent)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: agent does not support Job rerun", apperrors.ErrUnsupportedOperation)
			}
			return runner.RerunJob(ctx, namespace, name, expectedUID, requestedJobName)
		},
		func(d DirectWorkloads) (domainresource.JobDetailView, error) {
			if fromCronJob {
				triggerer, ok := d.(directCronJobTrigger)
				if !ok {
					return domainresource.JobDetailView{}, fmt.Errorf("%w: direct backend does not support CronJob manual trigger", apperrors.ErrUnsupportedOperation)
				}
				return triggerer.TriggerCronJob(ctx, clusterID, namespace, name, expectedUID, requestedJobName)
			}
			runner, ok := d.(directJobRerun)
			if !ok {
				return domainresource.JobDetailView{}, fmt.Errorf("%w: direct backend does not support Job rerun", apperrors.ErrUnsupportedOperation)
			}
			return runner.RerunJob(ctx, clusterID, namespace, name, expectedUID, requestedJobName)
		})
	if err != nil {
		_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, sourceKind, name, auditAction, "failure", err.Error())
		return domainresource.JobDetailView{}, err
	}
	item.AllowedActions = stringifyActions(decision.AllowedActions)
	summary := fmt.Sprintf("%s %s", successPrefix, item.Name)
	_ = w.recordAudit(ctx, principal, connection.Summary.ID, namespace, sourceKind, name, auditAction, "success", summary)
	w.recordOperation(ctx, principal, operationAction, connection.Summary.ID, namespace, sourceKind, name, summary, map[string]any{"jobName": item.Name})
	return item, nil
}

func (w *Workloads) TriggerCronJob(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name, expectedUID, jobName string) (domainresource.JobDetailView, error) {
	return w.executeBatchJobCreation(ctx, principal, clusterID, namespace, name, expectedUID, jobName, true)
}

func (w *Workloads) RerunJob(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name, expectedUID, newJobName string) (domainresource.JobDetailView, error) {
	return w.executeBatchJobCreation(ctx, principal, clusterID, namespace, name, expectedUID, newJobName, false)
}
