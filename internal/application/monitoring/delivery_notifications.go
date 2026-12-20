package monitoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	domainalert "github.com/opensoha/soha/internal/domain/alert"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// DeliverWorkflowNotification sends a real notification for a delivery batch or
// DAG workflow notify stage using configured monitoring notification policies
// and channels, persisting a DeliveryLog row per attempted channel.
func (s *Service) DeliverWorkflowNotification(ctx context.Context, req domainalert.WorkflowNotificationRequest) (domainalert.WorkflowNotificationResult, error) {
	var result domainalert.WorkflowNotificationResult
	eventID := firstNonEmpty(strings.TrimSpace(req.EventID), "delivery:"+uuid.NewString())
	now := time.Now().UTC()
	event := domainalert.AlertEvent{
		ID:           eventID,
		SourceType:   "delivery_workflow",
		SourceSystem: "soha",
		Fingerprint:  eventID,
		Title:        firstNonEmpty(strings.TrimSpace(req.Title), "Delivery workflow notification"),
		Summary:      strings.TrimSpace(req.Summary),
		Severity:     firstNonEmpty(strings.TrimSpace(req.Severity), "info"),
		Status:       firstNonEmpty(strings.TrimSpace(req.Status), "resolved"),
		Labels:       req.Labels,
		StartsAt:     now,
		LastSeenAt:   now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	outputs, err := s.resolveWorkflowNotificationOutputs(ctx, req, event, &result)
	if err != nil {
		return result, err
	}
	if len(outputs) == 0 {
		if result.SkippedCount == 0 && result.FailedCount == 0 {
			result.SkippedCount = 1
			result.Summary = "no enabled notification channels configured"
		}
		return result, nil
	}

	for _, output := range outputs {
		channelID := stringValue(output["channelId"], "")
		if channelID != "" {
			result.ChannelIDs = append(result.ChannelIDs, channelID)
		}
		status := "failed"
		summary := stringValue(output["summary"], "notification preview failed")
		if output["status"] != "preview_failed" {
			status, summary, _ = s.sendNotificationOutput(ctx, output)
		}
		switch status {
		case "delivered", "sent":
			result.DeliveredCount++
		case "skipped":
			result.SkippedCount++
		default:
			result.FailedCount++
		}
		if s.deliveryLogs != nil {
			meta := map[string]any{"source": "delivery_workflow"}
			if req.PolicyID != "" {
				meta["policyId"] = req.PolicyID
			}
			_ = s.deliveryLogs.CreateDeliveryLog(ctx, domainalert.DeliveryLog{
				ID:        "delivery:" + uuid.NewString(),
				AlertID:   eventID,
				ChannelID: channelID,
				Status:    status,
				Summary:   summary,
				Metadata:  meta,
				CreatedAt: time.Now().UTC(),
			})
		}
	}
	result.Summary = fmt.Sprintf("notifications delivered=%d skipped=%d failed=%d", result.DeliveredCount, result.SkippedCount, result.FailedCount)
	if result.FailedCount > 0 {
		return result, fmt.Errorf("%w: %s", apperrors.ErrServiceUnavailable, result.Summary)
	}
	return result, nil
}

func (s *Service) resolveWorkflowNotificationOutputs(
	ctx context.Context,
	req domainalert.WorkflowNotificationRequest,
	event domainalert.AlertEvent,
	result *domainalert.WorkflowNotificationResult,
) ([]map[string]any, error) {
	if policyID := strings.TrimSpace(req.PolicyID); policyID != "" {
		if s.notificationPolicies == nil {
			return nil, fmt.Errorf("%w: notification policies are unavailable", apperrors.ErrServiceUnavailable)
		}
		policies, err := s.notificationPolicies.ListNotificationPolicies(ctx)
		if err != nil {
			return nil, err
		}
		for _, policy := range policies {
			if policy.ID == policyID && policy.Enabled {
				return s.buildNotificationOutputs(ctx, policy, event), nil
			}
		}
		return nil, fmt.Errorf("%w: notification policy %q is missing or disabled", apperrors.ErrInvalidArgument, policyID)
	}
	if s.channels == nil {
		return nil, fmt.Errorf("%w: notification channels are unavailable", apperrors.ErrServiceUnavailable)
	}
	channels, err := s.channels.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	var templates []domainalert.NotificationTemplate
	if s.notificationTemplates != nil {
		templates, _ = s.notificationTemplates.ListNotificationTemplates(ctx)
	}
	if len(req.ChannelIDs) > 0 {
		outputs := make([]map[string]any, 0, len(req.ChannelIDs))
		for _, ref := range req.ChannelIDs {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			var matched *domainalert.NotificationChannel
			for i := range channels {
				if (channels[i].ID == ref || channels[i].Name == ref) && channels[i].Enabled {
					matched = &channels[i]
					break
				}
			}
			if matched == nil {
				result.FailedCount++
				outputs = append(outputs, map[string]any{
					"status":    "preview_failed",
					"summary":   fmt.Sprintf("notification channel %q is missing or disabled", ref),
					"channelId": ref,
				})
				continue
			}
			outputs = append(outputs, s.renderNotificationOutput(domainalert.NotificationPolicy{}, *matched, templates, event, nil))
		}
		return outputs, nil
	}
	outputs := make([]map[string]any, 0, len(channels))
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		outputs = append(outputs, s.renderNotificationOutput(domainalert.NotificationPolicy{}, channel, templates, event, nil))
	}
	return outputs, nil
}
