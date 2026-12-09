package delivery

import (
	"errors"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestValidateVMDeployDir(t *testing.T) {
	validDirs := []string{
		"/opt/soha/orders-api",
		"/srv/soha/payments/worker",
		"/var/lib/soha/apps/edge-gateway",
		"/home/deploy/my-app",
	}
	for _, dir := range validDirs {
		got, err := ValidateVMDeployDir(dir)
		if err != nil || got != dir {
			t.Fatalf("expected valid dir %q, got %q err=%v", dir, got, err)
		}
	}

	invalidDirs := []string{
		"",
		"/",
		"/etc/nginx",
		"/opt/soha",
		"/opt/soha/",
		"/opt/soha/../etc/passwd",
		"/opt/soha/app;rm -rf /",
		"/opt/soha/app$(id)",
		"/opt/soha/app with space",
		"relative/path",
	}
	for _, dir := range invalidDirs {
		if _, err := ValidateVMDeployDir(dir); err == nil {
			t.Fatalf("expected invalid deployDir %q to fail", dir)
		}
	}
}

func TestVMCommandDiffAndSanitization(t *testing.T) {
	prev := &sohaapi.VMDeliveryConfiguration{
		VMIDs:         []string{"vm-1"},
		TransportMode: VMTransportAuto,
		DeployDir:     "/opt/soha/demo",
		ReloadCommand: "systemctl reload demo",
	}
	// #nosec G101 -- Synthetic command fixture verifying credential redaction in command diffs.
	next := &sohaapi.VMDeliveryConfiguration{
		VMIDs:         []string{"vm-1"},
		TransportMode: VMTransportAuto,
		DeployDir:     "/opt/soha/demo",
		ReloadCommand: "curl -H 'Authorization: Bearer secret-tok-123' https://admin:pass123@127.0.0.1:8080/reload --data password=mysecret",
	}
	if !VMCommandsChanged(prev, next) {
		t.Fatal("expected VMCommandsChanged to detect reloadCommand update")
	}
	diff := BuildVMCommandDiff(prev, next)
	if len(diff) != 1 || diff[0].Field != "reloadCommand" {
		t.Fatalf("unexpected diff: %+v", diff)
	}
	preview := diff[0].SanitizedPreview
	for _, secret := range []string{"secret-tok-123", "pass123", "mysecret"} {
		if strings.Contains(preview, secret) {
			t.Fatalf("expected secret %q redacted from sanitized preview %q", secret, preview)
		}
	}
}

func TestValidateVMDeliveryCommandNormalization(t *testing.T) {
	for _, field := range []string{"unpack", "reload", "health check"} {
		t.Run(field, func(t *testing.T) {
			cfg := &sohaapi.VMDeliveryConfiguration{
				VMIDs: []string{"vm-1"}, TransportMode: VMTransportAuto, DeployDir: "/opt/soha/demo",
				HealthCheck: &sohaapi.VMHealthCheckSpec{Kind: "command", Command: "true"},
			}
			commands := map[string]*string{"unpack": &cfg.UnpackCommand, "reload": &cfg.ReloadCommand, "health check": &cfg.HealthCheck.Command}
			*commands[field] = " \t\n "
			if err := ValidateVMDeliveryConfiguration(cfg); !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("whitespace command error = %v", err)
			}
			*commands[field] = " \t echo ready \n "
			if err := ValidateVMDeliveryConfiguration(cfg); err != nil || *commands[field] != "echo ready" {
				t.Fatalf("normalized command = %q, error = %v", *commands[field], err)
			}
		})
	}
}

func TestValidateVMHTTPHealthLoopback(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:8080/health", "https://[::1]/health", "http://localhost/health"} {
		if err := validateVMHealthCheck(&sohaapi.VMHealthCheckSpec{Kind: "http", URL: raw}); err != nil {
			t.Errorf("%q: %v", raw, err)
		}
	}
	for _, raw := range []string{"http://example.com", "http://10.0.0.1", "http://169.254.169.254", "http://127.0.0.2", "https://localhost.example.com", "http://user@localhost"} {
		if err := validateVMHealthCheck(&sohaapi.VMHealthCheckSpec{Kind: "http", URL: raw}); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Errorf("%q: expected rejection, got %v", raw, err)
		}
	}
}

func TestSummarizeVMDeploymentSixHostPartialSuccess(t *testing.T) {
	hosts := []VMHostExecution{
		{VMID: "vm-1", ExecutionStatus: VMExecCompleted, TargetEffectiveStatus: VMEffectiveSwitched, VerificationStatus: VMVerifyPassed},
		{VMID: "vm-2", ExecutionStatus: VMExecCompleted, TargetEffectiveStatus: VMEffectiveSwitched, VerificationStatus: VMVerifyPassed},
		{VMID: "vm-3", ExecutionStatus: VMExecCompleted, TargetEffectiveStatus: VMEffectiveSwitched, VerificationStatus: VMVerifyPassed},
		{VMID: "vm-4", ExecutionStatus: VMExecUnknown, TargetEffectiveStatus: VMEffectiveUnknown, VerificationStatus: VMVerifyUnknown},
		{VMID: "vm-5", ExecutionStatus: VMExecFailed, TargetEffectiveStatus: VMEffectiveUnchanged, VerificationStatus: VMVerifyFailed},
		{VMID: "vm-6", ExecutionStatus: VMExecCanceled, TargetEffectiveStatus: VMEffectiveUnchanged, VerificationStatus: VMVerifyPending},
	}
	summary, status, recovery := SummarizeVMDeployment(hosts)
	if status != VMDeployStatusPartialSuccess {
		t.Fatalf("want partial_success, got %s", status)
	}
	if summary.SwitchedCount != 3 || summary.UnknownCount != 1 || summary.UnchangedCount != 2 || summary.VerifiedCount != 3 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	joined := strings.Join(recovery, ",")
	if !strings.Contains(joined, "reprobe") || !strings.Contains(joined, "create_rollback_plan") {
		t.Fatalf("expected reprobe and create_rollback_plan while unknown exists, got %v", recovery)
	}
	if strings.Contains(joined, "retry_failed_hosts") {
		t.Fatalf("expected retry_failed_hosts gated until unknown hosts are reprobed, got %v", recovery)
	}

	// After reprobe resolves vm-4 to unchanged, retry_failed_hosts unlocks!
	hosts[3].ExecutionStatus = VMExecFailed
	hosts[3].TargetEffectiveStatus = VMEffectiveUnchanged
	_, status2, recovery2 := SummarizeVMDeployment(hosts)
	if status2 != VMDeployStatusPartialSuccess || !strings.Contains(strings.Join(recovery2, ","), "retry_failed_hosts") {
		t.Fatalf("expected retry_failed_hosts unlocked after reprobe, status=%s recovery=%v", status2, recovery2)
	}
}

func TestSummarizeVMDeploymentKeepsQueuedWavesActive(t *testing.T) {
	queued := VMHostExecution{WaveIndex: 1, ExecutionStatus: VMExecQueued, TargetEffectiveStatus: VMEffectiveUnchanged}
	for _, tc := range []struct {
		name  string
		first VMHostExecution
		want  string
	}{
		{"all queued", VMHostExecution{ExecutionStatus: VMExecQueued}, VMDeployStatusQueued},
		{"first succeeded", VMHostExecution{ExecutionStatus: VMExecCompleted, TargetEffectiveStatus: VMEffectiveSwitched, VerificationStatus: VMVerifyPassed}, VMDeployStatusRunning},
		{"first failed", VMHostExecution{ExecutionStatus: VMExecFailed, VerificationStatus: VMVerifyFailed}, VMDeployStatusRunning},
		{"first unknown", VMHostExecution{ExecutionStatus: VMExecUnknown, TargetEffectiveStatus: VMEffectiveUnknown}, VMDeployStatusRunning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, status, actions := SummarizeVMDeployment([]VMHostExecution{tc.first, queued})
			if status != tc.want || len(actions) != 1 || actions[0] != "cancel" {
				t.Fatalf("status/actions = %s/%v, want %s/[cancel]", status, actions, tc.want)
			}
		})
	}
}
