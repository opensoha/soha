package resource

import (
	"fmt"
	"strings"
	"time"
)

const (
	TLSLifecycleFeature          = "network.tls-lifecycle.v1"
	TLSCertificateRetryAction    = "platform.network.certificates.retry"
	TLSCertificateRetryAgentPath = "/api/v1/platform/network/tls-certificates/retry"
)

type TLSCertificateManager struct {
	Namespace       string     `json:"namespace"`
	Name            string     `json:"name"`
	UID             string     `json:"uid"`
	ResourceVersion string     `json:"resourceVersion"`
	Ready           string     `json:"ready,omitempty"`
	Issuing         string     `json:"issuing,omitempty"`
	Reason          string     `json:"reason,omitempty"`
	RenewalTime     *time.Time `json:"renewalTime,omitempty"`
	LastIssuedAt    *time.Time `json:"lastIssuedAt,omitempty"`
	LastFailureTime *time.Time `json:"lastFailureTime,omitempty"`
	Revision        int64      `json:"revision,omitempty"`
}

// TLSCertificateBinding is the Agent's closed projection of Certificate.spec.secretName and status.
type TLSCertificateBinding struct {
	SecretName string                `json:"secretName"`
	Manager    TLSCertificateManager `json:"manager"`
}

type TLSCertificateManagerList struct {
	Items     []TLSCertificateBinding `json:"items"`
	Available bool                    `json:"available"`
	Partial   bool                    `json:"partial"`
}

type TLSCertificateRetryInput struct {
	UID             string `json:"uid"`
	ResourceVersion string `json:"resourceVersion"`
	SecretName      string `json:"secretName"`
}

func (i TLSCertificateRetryInput) Validate() error {
	if !validTLSIdentity(i.UID, 128) || !validTLSIdentity(i.ResourceVersion, 128) || !validTLSIdentity(i.SecretName, 253) {
		return fmt.Errorf("uid, resourceVersion and secretName are required and must be bounded")
	}
	return nil
}

func validTLSIdentity(value string, limit int) bool {
	return value != "" && len(value) <= limit && !strings.ContainsAny(value, " /\t\r\n\x00")
}

type TLSCertificateRetryRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	TLSCertificateRetryInput
}

type TLSCertificateRetryResult struct {
	Outcome     string                `json:"outcome"`
	Certificate TLSCertificateManager `json:"certificate"`
	AcceptedAt  time.Time             `json:"acceptedAt"`
}

// TLSCertificateFailed uses current condition observations and controller failure evidence.
func TLSCertificateFailed(manager TLSCertificateManager) bool {
	return manager.Issuing != "True" && (manager.Issuing == "False" || manager.Ready == "False" && manager.LastFailureTime != nil)
}

// RetryableTLSCertificate requires a failed issuance and a fenced resource identity.
// The runtime rechecks both against the current Certificate before writing.
func RetryableTLSCertificate(manager TLSCertificateManager) bool {
	return manager.UID != "" && manager.ResourceVersion != "" && TLSCertificateFailed(manager)
}
