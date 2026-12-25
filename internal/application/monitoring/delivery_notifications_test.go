package monitoring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	domainalert "github.com/opensoha/soha/internal/domain/alert"
	"github.com/stretchr/testify/require"
)

type workflowNotifyChannelRepo struct {
	channels []domainalert.NotificationChannel
}

func (r *workflowNotifyChannelRepo) ListChannels(context.Context) ([]domainalert.NotificationChannel, error) {
	return r.channels, nil
}
func (r *workflowNotifyChannelRepo) CreateChannel(context.Context, domainalert.ChannelInput) (domainalert.NotificationChannel, error) {
	return domainalert.NotificationChannel{}, nil
}
func (r *workflowNotifyChannelRepo) UpdateChannel(context.Context, string, domainalert.ChannelInput) (domainalert.NotificationChannel, error) {
	return domainalert.NotificationChannel{}, nil
}

type workflowNotifyLogRepo struct {
	logs []domainalert.DeliveryLog
}

func (r *workflowNotifyLogRepo) ListDeliveryLogs(context.Context, domainalert.DeliveryFilter) ([]domainalert.DeliveryLog, error) {
	return r.logs, nil
}
func (r *workflowNotifyLogRepo) CreateDeliveryLog(_ context.Context, log domainalert.DeliveryLog) error {
	r.logs = append(r.logs, log)
	return nil
}

type workflowNotifyPolicyRepo struct {
	policies []domainalert.NotificationPolicy
}

func (r *workflowNotifyPolicyRepo) ListNotificationPolicies(context.Context) ([]domainalert.NotificationPolicy, error) {
	return r.policies, nil
}
func (r *workflowNotifyPolicyRepo) CreateNotificationPolicy(context.Context, domainalert.NotificationPolicyInput) (domainalert.NotificationPolicy, error) {
	return domainalert.NotificationPolicy{}, nil
}
func (r *workflowNotifyPolicyRepo) UpdateNotificationPolicy(context.Context, string, domainalert.NotificationPolicyInput) (domainalert.NotificationPolicy, error) {
	return domainalert.NotificationPolicy{}, nil
}

func TestDeliverWorkflowNotification(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	logRepo := &workflowNotifyLogRepo{}
	svc := &Service{
		httpClient: server.Client(),
		channels: &workflowNotifyChannelRepo{
			channels: []domainalert.NotificationChannel{
				{ID: "ch-ops", Name: "ops-webhook", ChannelType: "webhook", Enabled: true, Config: map[string]any{"url": server.URL}},
			},
		},
		notificationPolicies: &workflowNotifyPolicyRepo{
			policies: []domainalert.NotificationPolicy{
				{ID: "pol-1", Name: "release", Enabled: true, ChannelRefs: []string{"ch-ops"}},
			},
		},
		deliveryLogs: logRepo,
	}

	res, err := svc.DeliverWorkflowNotification(t.Context(), domainalert.WorkflowNotificationRequest{
		EventID: "ev-1", ChannelIDs: []string{"ch-ops"}, Title: "Release complete", Summary: "v1.0.0",
	})
	require.NoError(t, err)
	require.Equal(t, 1, res.DeliveredCount)
	require.Equal(t, int32(1), hits.Load())
	require.Len(t, logRepo.logs, 1)
	require.Equal(t, "delivered", logRepo.logs[0].Status)

	res, err = svc.DeliverWorkflowNotification(t.Context(), domainalert.WorkflowNotificationRequest{
		EventID: "ev-2", PolicyID: "pol-1", Title: "Policy notify",
	})
	require.NoError(t, err)
	require.Equal(t, 1, res.DeliveredCount)
	require.Equal(t, int32(2), hits.Load())
	require.Len(t, logRepo.logs, 2)

	_, err = svc.DeliverWorkflowNotification(t.Context(), domainalert.WorkflowNotificationRequest{
		EventID: "ev-3", PolicyID: "missing",
	})
	require.Error(t, err)

	// Empty PolicyID + empty ChannelIDs must skip instead of broadcasting globally.
	res, err = svc.DeliverWorkflowNotification(t.Context(), domainalert.WorkflowNotificationRequest{
		EventID: "ev-4", Title: "Unscoped notify",
	})
	require.NoError(t, err)
	require.Equal(t, 0, res.DeliveredCount)
	require.Equal(t, 0, res.FailedCount)
	require.Equal(t, 1, res.SkippedCount)
	require.Equal(t, int32(2), hits.Load())

	// Channel name alone must not match; missing channel is counted strictly once.
	res, err = svc.DeliverWorkflowNotification(t.Context(), domainalert.WorkflowNotificationRequest{
		EventID: "ev-5", ChannelIDs: []string{"ops-webhook"}, Title: "By name",
	})
	require.Error(t, err)
	require.Equal(t, 0, res.DeliveredCount)
	require.Equal(t, 1, res.FailedCount)
	require.Equal(t, int32(2), hits.Load())
}
