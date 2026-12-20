package alert

// WorkflowNotificationRequest describes a notification emitted by a delivery
// batch or DAG workflow notify stage.
type WorkflowNotificationRequest struct {
	EventID    string
	PolicyID   string
	ChannelIDs []string
	Title      string
	Summary    string
	Severity   string
	Status     string
	Labels     map[string]string
}

// WorkflowNotificationResult reports the concrete delivery outcome returned by
// the monitoring notification dispatcher.
type WorkflowNotificationResult struct {
	DeliveredCount int
	SkippedCount   int
	FailedCount    int
	ChannelIDs     []string
	Summary        string
}
