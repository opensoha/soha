package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

var tlsCertificateGVR = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}

func TLSCertificateResources(client dynamic.Interface, namespace string) dynamic.ResourceInterface {
	return client.Resource(tlsCertificateGVR).Namespace(namespace)
}

// ListTLSCertificateManagers projects at most one bounded Kubernetes page. A
// truncated list cannot prove that a Secret has exactly one manager.
func ListTLSCertificateManagers(ctx context.Context, client dynamic.ResourceInterface) (cr.TLSCertificateManagerList, error) {
	list, err := client.List(ctx, metav1.ListOptions{Limit: 500})
	if apierrors.IsNotFound(err) {
		return cr.TLSCertificateManagerList{}, nil
	}
	if err != nil {
		return cr.TLSCertificateManagerList{}, err
	}
	result := cr.TLSCertificateManagerList{Available: true, Partial: list.GetContinue() != "" || len(list.Items) > 500}
	for i := range list.Items[:min(len(list.Items), 500)] {
		item := &list.Items[i]
		secret, _, _ := unstructured.NestedString(item.Object, "spec", "secretName")
		if secret != "" && item.GetDeletionTimestamp() == nil {
			result.Items = append(result.Items, cr.TLSCertificateBinding{SecretName: secret, Manager: tlsManager(item)})
		}
	}
	return result, nil
}

func tlsManager(item *unstructured.Unstructured) cr.TLSCertificateManager {
	manager := cr.TLSCertificateManager{
		Namespace: item.GetNamespace(), Name: item.GetName(), UID: string(item.GetUID()), ResourceVersion: item.GetResourceVersion(),
	}
	manager.Revision, _, _ = unstructured.NestedInt64(item.Object, "status", "revision")
	manager.RenewalTime = tlsStatusTime(item, "renewalTime")
	manager.LastFailureTime = tlsStatusTime(item, "lastFailureTime")
	if manager.Revision > 0 {
		manager.LastIssuedAt = tlsStatusTime(item, "notBefore")
	}
	conditions, _, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	var readyReason string
	for _, raw := range conditions {
		condition, _ := raw.(map[string]any)
		if generation, _, _ := unstructured.NestedInt64(condition, "observedGeneration"); generation != 0 && generation != item.GetGeneration() {
			continue
		}
		status, _ := condition["status"].(string)
		if status != "True" && status != "False" && status != "Unknown" {
			continue
		}
		switch condition["type"] {
		case "Ready":
			manager.Ready = status
			readyReason = safeTLSConditionReason(condition["reason"])
		case "Issuing":
			manager.Issuing = status
			manager.Reason = safeTLSConditionReason(condition["reason"])
			if status == "False" && manager.LastFailureTime == nil {
				if t, err := time.Parse(time.RFC3339, fmt.Sprint(condition["lastTransitionTime"])); err == nil {
					manager.LastFailureTime = &t
				}
			}
		}
	}
	if manager.Reason == "" && manager.Issuing != "True" {
		manager.Reason = readyReason
	}
	return manager
}

func safeTLSConditionReason(raw any) string {
	// Only known controller codes are exposed. Reasons and messages are otherwise
	// free-form, and can carry information about providers or downstream resources.
	reason, ok := raw.(string)
	if !ok {
		return ""
	}
	switch reason {
	case "ManuallyTriggered", "DoesNotExist", "Expired", "Renewing", "SecretMismatch", "IncorrectIssuer", "InvalidKeyPair", "Failed", "Pending", "Issued", "RequestChanged", "InvalidRequest", "MissingData":
		return reason
	default:
		return ""
	}
}

func tlsStatusTime(item *unstructured.Unstructured, field string) *time.Time {
	value, _, _ := unstructured.NestedString(item.Object, "status", field)
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &t
}

func RetryTLSCertificate(ctx context.Context, client dynamic.ResourceInterface, update func(context.Context, *unstructured.Unstructured) (*unstructured.Unstructured, error), name string, input cr.TLSCertificateRetryInput) (cr.TLSCertificateRetryResult, error) {
	var result cr.TLSCertificateRetryResult
	if err := input.Validate(); err != nil {
		return result, apierrors.NewBadRequest(err.Error())
	}
	current, err := client.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return result, err
	}
	manager := tlsManager(current)
	secret, _, _ := unstructured.NestedString(current.Object, "spec", "secretName")
	if manager.UID != input.UID || manager.ResourceVersion != input.ResourceVersion || secret != input.SecretName || current.GetDeletionTimestamp() != nil {
		return result, tlsRetryConflict(name, "Certificate changed, refresh before retrying")
	}
	result = cr.TLSCertificateRetryResult{Outcome: "already_issuing", Certificate: manager, AcceptedAt: time.Now().UTC()}
	if manager.Issuing == "True" {
		return result, nil
	}
	if !cr.RetryableTLSCertificate(manager) {
		return cr.TLSCertificateRetryResult{}, tlsRetryConflict(name, "Certificate is not in a retryable state")
	}
	// Match cmctl renew. Preserve spec and every unrelated condition. The status
	// subresource applies the update with the original UID and resource version.
	conditions, _, err := unstructured.NestedSlice(current.Object, "status", "conditions")
	if err != nil {
		return cr.TLSCertificateRetryResult{}, tlsRetryConflict(name, "Certificate conditions are invalid")
	}
	updated := current.DeepCopy()
	transition := result.AcceptedAt.Format(time.RFC3339Nano)
	condition := map[string]any{"type": "Issuing", "status": "True", "reason": "ManuallyTriggered", "message": "Certificate re-issuance manually triggered", "lastTransitionTime": transition, "observedGeneration": current.GetGeneration()}
	found := false
	for i, raw := range conditions {
		entry, _ := raw.(map[string]any)
		if entry["type"] == "Issuing" {
			conditions[i], found = condition, true
			break
		}
	}
	if !found {
		conditions = append(conditions, condition)
	}
	if err := unstructured.SetNestedSlice(updated.Object, conditions, "status", "conditions"); err != nil {
		return cr.TLSCertificateRetryResult{}, err
	}
	writeCtx, cancelWrite := context.WithTimeout(ctx, 3*time.Second)
	updated, err = update(writeCtx, updated)
	cancelWrite()
	if err == nil {
		result.Outcome = "accepted"
		result.Certificate = tlsManager(updated)
		return result, nil
	}
	switch apierrors.ReasonForError(err) {
	case metav1.StatusReasonBadRequest, metav1.StatusReasonInvalid, metav1.StatusReasonUnauthorized,
		metav1.StatusReasonForbidden, metav1.StatusReasonNotFound, metav1.StatusReasonConflict, metav1.StatusReasonMethodNotAllowed:
		return cr.TLSCertificateRetryResult{}, err
	}
	// A transport or intermediary may fail after the write commits. Only read back.
	result.Outcome = "unknown"
	readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancelRead()
	observed, err := client.Get(readCtx, name, metav1.GetOptions{})
	if err != nil || string(observed.GetUID()) != input.UID || observed.GetResourceVersion() == input.ResourceVersion {
		return result, nil
	}
	observedManager := tlsManager(observed)
	result.Certificate = observedManager
	observedConditions, _, _ := unstructured.NestedSlice(observed.Object, "status", "conditions")
	for _, raw := range observedConditions {
		entry, _ := raw.(map[string]any)
		if entry["type"] == "Issuing" && entry["status"] == "True" && entry["reason"] == "ManuallyTriggered" && entry["lastTransitionTime"] == transition {
			result.Outcome = "accepted"
			break
		}
	}
	return result, nil
}

// UpdateTLSCertificateStatus disables client-go retries for the guarded write.
// A caller may confirm an ambiguous outcome only by reading the resource back.
func UpdateTLSCertificateStatus(ctx context.Context, config *rest.Config, item *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if config == nil {
		return nil, errors.New("the Kubernetes REST client is unavailable")
	}
	baseClient, err := rest.HTTPClientFor(config)
	if err != nil {
		return nil, err
	}
	// HTTPClientFor may return http.DefaultClient. Copy it so the redirect
	// policy below is isolated to this status write.
	httpClient := *baseClient
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("redirects are not allowed for Kubernetes status updates")
	}
	core, err := corev1.NewForConfigAndClient(config, &httpClient)
	if err != nil {
		return nil, err
	}
	client := core.RESTClient()
	body, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	result, err := client.Put().AbsPath("/apis/cert-manager.io/v1/namespaces", item.GetNamespace(), "certificates", item.GetName(), "status").
		MaxRetries(0).SetHeader("Content-Type", "application/json").SetHeader("Accept", "application/json").Body(body).Do(ctx).Raw()
	if err != nil {
		return nil, err
	}
	var updated unstructured.Unstructured
	if err := json.Unmarshal(result, &updated); err != nil || updated.GetUID() != item.GetUID() || updated.GetResourceVersion() == "" || updated.GetResourceVersion() == item.GetResourceVersion() {
		return nil, context.DeadlineExceeded // An unconfirmed mutation requires readback.
	}
	return &updated, nil
}

func tlsRetryConflict(name, reason string) error {
	return apierrors.NewConflict(tlsCertificateGVR.GroupResource(), name, fmt.Errorf("%s", reason))
}
