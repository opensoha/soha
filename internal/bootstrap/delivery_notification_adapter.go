package bootstrap

import (
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appworkflow "github.com/opensoha/soha/internal/application/workflow"
)

func wireDeliveryNotifications(delivery *appdelivery.Service, workflow *appworkflow.Service, core *coreServices) {
	if core.monitoringService == nil {
		return
	}
	if delivery != nil {
		delivery.SetDeliveryNotifier(core.monitoringService)
	}
	if workflow != nil {
		workflow.SetWorkflowNotifier(core.monitoringService)
	}
}
