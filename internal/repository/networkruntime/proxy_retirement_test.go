package networkruntime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	proxy "github.com/opensoha/soha/internal/domain/networkproxy"
	domain "github.com/opensoha/soha/internal/domain/networkruntime"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestRetiredProxyCannotConsumeExistingEnrollment(t *testing.T) {
	db, mock := passwordTestDB(t)
	repo := &Repository{db: db}
	now := time.Now().UTC()
	input := domain.EnrollmentConsumption{
		EnrollmentID: "enrollment", ChallengeID: "challenge", TokenHash: "hash", RuntimeID: "retired",
		RuntimeKind: "proxy", DeviceID: "retired", NotBefore: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), ConsumedAt: now,
	}
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT .* FROM "network_runtime_enrollments".*FOR UPDATE`).WithArgs(input.EnrollmentID, input.ChallengeID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"status", "challenge_hash", "runtime_id", "runtime_kind", "device_id", "expires_at"}).
			AddRow(domain.EnrollmentPending, input.TokenHash, input.RuntimeID, input.RuntimeKind, input.DeviceID, now.Add(time.Minute)))
	mock.ExpectQuery(`SELECT EXISTS .* FROM network_proxy_instances .* id = .* AND engine IN \(\$2,\$3\)`).WithArgs(input.RuntimeID, proxy.EngineSingBox, proxy.EngineV2Ray).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectRollback()
	credential, configuration, err := repo.ConsumeEnrollment(context.Background(), input, domain.PolicySnapshot{}, now.Add(time.Minute))
	if !errors.Is(err, apperrors.ErrGone) || credential.ID != "" || configuration.RuntimeID != "" {
		t.Fatalf("retired enrollment returned credential %q, configuration for %q and error %v", credential.ID, configuration.RuntimeID, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActiveCredentialExcludesRetiredProxy(t *testing.T) {
	for _, kind := range []string{"retired", "supported-proxy", "endpoint"} {
		t.Run(kind, func(t *testing.T) {
			db, mock := passwordTestDB(t)
			repo := &Repository{db: db}
			now := time.Now().UTC()
			rows := sqlmock.NewRows([]string{"id", "runtime_kind", "runtime_id"})
			if kind != "retired" {
				if kind == "endpoint" {
					rows.AddRow("credential", "endpoint", "same-id-as-proxy")
				} else {
					rows.AddRow("credential", "proxy", "supported")
				}
			}
			mock.ExpectQuery(`(?s)SELECT .* FROM "network_runtime_credentials".*NOT EXISTS \(SELECT FROM network_endpoint_onboarding_requests request.*request\.runtime_id = network_runtime_credentials\.runtime_id\).*AND \(+runtime_kind <> 'proxy' OR NOT EXISTS.*p\.tenant_id = network_runtime_credentials\.tenant_id.*p\.workspace_id = network_runtime_credentials\.workspace_id.*p\.id = network_runtime_credentials\.runtime_id AND p\.engine IN \(\$5,\$6\)`).
				WithArgs("fingerprint", domain.CredentialActive, now, now, proxy.EngineSingBox, proxy.EngineV2Ray, 1).WillReturnRows(rows)
			if kind == "retired" {
				mock.ExpectQuery(`SELECT c\.\* FROM network_runtime_credentials c JOIN network_endpoint_credential_generations g.*soha_endpoint_generation_current.*`).
					WithArgs("fingerprint", "fingerprint", now, 1).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}
			credential, err := repo.ActiveCredential(context.Background(), "fingerprint", now)
			if kind == "retired" {
				if !errors.Is(err, apperrors.ErrUnauthorized) || credential.ID != "" {
					t.Fatalf("retired credential = %q, %v", credential.ID, err)
				}
			} else if err != nil || credential.ID != "credential" {
				t.Fatalf("active credential = %q, %v", credential.ID, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
