package sohacli

import (
	"net/http"
	"net/url"
	"strconv"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func deliveryExecutionRequest(action string, ids []string, opt deliveryWorkbenchOptions) (deliveryWorkbenchRequest, error) {
	if action != "list" {
		return deliveryWorkbenchRequest{}, usageError{message: "executions support list (use delivery tasks, batches, or plans for execution controls)"}
	}
	if _, err := aiWorkbenchID(ids, false); err != nil {
		return deliveryWorkbenchRequest{}, err
	}
	if opt.limit < 1 || opt.limit > 100 {
		return deliveryWorkbenchRequest{}, usageError{message: "limit must be from 1 to 100"}
	}
	query := url.Values{"limit": {strconv.Itoa(opt.limit)}}
	for key, value := range map[string]string{
		"applicationId":            opt.application,
		"serviceId":                opt.service,
		"applicationEnvironmentId": opt.binding,
		"status":                   opt.status,
		"search":                   opt.search,
	} {
		if value != "" {
			query.Set(key, value)
		}
	}
	return deliveryWorkbenchRequest{
		method:  http.MethodGet,
		path:    "/api/v1/delivery/execution-history?" + query.Encode(),
		out:     &sohaapi.DeliveryExecutionHistoryEnvelope{},
		allowed: []string{"limit", "application-id", "service-id", "application-environment-id", "status", "search"},
	}, nil
}
