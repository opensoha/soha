package handlers

type WorkflowService interface {
	executionHistoryService
}

type WorkflowHandler struct {
	service WorkflowService
}

func NewWorkflowHandler(service WorkflowService) *WorkflowHandler {
	return &WorkflowHandler{service: service}
}
