package application

import (
	"errors"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestEffectiveServiceRoleAndOutputKind(t *testing.T) {
	for _, test := range []struct {
		service Service
		want    string
	}{
		{Service{ServiceKind: ServiceKindJob}, "job"},
		{Service{ServiceKind: ServiceKindExternalService}, "external"},
		{Service{ServiceKind: ServiceKindHelmRelease}, "service"},
		{Service{ServiceKind: ServiceKindKubernetesWorkload, ServiceRole: "artifact_package"}, "artifact_package"},
	} {
		if got := test.service.EffectiveServiceRole(); got != test.want {
			t.Errorf("effective service role = %q, want %q", got, test.want)
		}
	}
	if (BuildSource{}).EffectiveOutputKind() != "oci_image" || (BuildSource{OutputKind: "app_package"}).EffectiveOutputKind() != "app_package" {
		t.Fatal("effective output kind did not preserve the explicit value or default to oci_image")
	}
	if err := (ServiceInput{ServiceRole: "kubernetes_workload"}).ValidateServiceRole(); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid role error = %v", err)
	}
	if err := (BuildSourceInput{OutputKind: "dockerfile"}).ValidateOutputKind(); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid output kind error = %v", err)
	}
}
