package catalog

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

func TestValidateVMTargets(t *testing.T) {
	legacy := domaincatalog.ReleaseTargetInput{TargetKind: "k8s_workload", ExecutorKind: "k8s_job_runner"}
	target := vmCatalogTarget()
	target.VM.VMIDs[0] = " vm-1 "
	target.VM.CommandRevision = -1
	targets := []domaincatalog.ReleaseTargetInput{legacy, target}
	require.NoError(t, validateVMTargets(targets))
	require.Equal(t, legacy, targets[0])
	require.Equal(t, "VirtualMachineGroup", targets[1].WorkloadKind)
	require.Equal(t, "vm-1", targets[1].WorkloadName)
	require.Equal(t, []string{"vm-1"}, targets[1].VM.VMIDs)
	require.Equal(t, 5, targets[1].VM.KeepReleases)
	require.Equal(t, 1, targets[1].VM.CommandRevision)

	target.WorkloadKind, target.WorkloadName = "CustomGroup", "frontend"
	target.VM.KeepReleases, target.VM.CommandRevision = 2, 3
	targets = []domaincatalog.ReleaseTargetInput{target}
	require.NoError(t, validateVMTargets(targets))
	require.Equal(t, target, targets[0])
}

func TestVMPreservedTargetValidationDoesNotMutateStoredHealthCommand(t *testing.T) {
	target := vmCatalogTarget()
	target.VM.HealthCheck = &sohaapi.VMHealthCheckSpec{Kind: "command", Command: " true "}
	stored := domaincatalog.ApplicationEnvironment{Targets: []domaincatalog.ReleaseTarget{{VM: target.VM}}}
	validation := domaincatalog.ApplicationEnvironmentInput{Targets: []domaincatalog.ReleaseTargetInput{target}}

	preserveVMTargetsForValidation(&validation, stored)
	require.NoError(t, validateVMTargets(validation.Targets))
	require.Equal(t, "true", validation.Targets[0].VM.HealthCheck.Command)
	require.Equal(t, " true ", stored.Targets[0].VM.HealthCheck.Command)
}

func TestValidateVMTargetsRejectsInvalidConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*domaincatalog.ReleaseTargetInput)
	}{
		{"executor alone triggers validation", func(t *domaincatalog.ReleaseTargetInput) { t.VM, t.TargetKind = nil, "" }},
		{"target kind alone triggers validation", func(t *domaincatalog.ReleaseTargetInput) { t.VM, t.ExecutorKind = nil, "" }},
		{"trimmed marker triggers validation", func(t *domaincatalog.ReleaseTargetInput) {
			t.VM, t.ExecutorKind, t.TargetKind = nil, " vm_package ", ""
		}},
		{"VM config on legacy target", func(t *domaincatalog.ReleaseTargetInput) {
			t.ExecutorKind, t.TargetKind = "k8s_job_runner", "k8s_workload"
		}},
		{"noncanonical kind", func(t *domaincatalog.ReleaseTargetInput) { t.TargetKind = " vm_host " }},
		{"Docker config", func(t *domaincatalog.ReleaseTargetInput) { t.Docker = &sohaapi.DockerDeliveryConfiguration{} }},
		{"Helm config", func(t *domaincatalog.ReleaseTargetInput) { t.Helm = &sohaapi.HelmDeliveryConfiguration{} }},
		{"artifact publish config", func(t *domaincatalog.ReleaseTargetInput) { t.ArtifactPublish = &sohaapi.ArtifactPublishConfiguration{} }},
		{"cluster", func(t *domaincatalog.ReleaseTargetInput) { t.ClusterID = "cluster" }},
		{"namespace", func(t *domaincatalog.ReleaseTargetInput) { t.Namespace = "ns" }},
		{"no VM IDs", func(t *domaincatalog.ReleaseTargetInput) { t.VM.VMIDs = nil }},
		{"duplicate VM IDs", func(t *domaincatalog.ReleaseTargetInput) { t.VM.VMIDs = []string{"vm-1", " vm-1 "} }},
		{"invalid deploy directory", func(t *domaincatalog.ReleaseTargetInput) { t.VM.DeployDir = "/etc" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := vmCatalogTarget()
			tt.change(&target)
			require.ErrorIs(t, validateVMTargets([]domaincatalog.ReleaseTargetInput{target}), apperrors.ErrInvalidArgument)
		})
	}
}

func TestVMCommandEditPermissionsUseServiceWorkloadFallback(t *testing.T) {
	target := vmCatalogTarget()
	target.ID, target.ServiceID, target.WorkloadName = "", "service", "frontend"
	target.VM.ReloadCommand, target.VM.CommandRevision = "echo reload", 99
	prior := *target.VM
	prior.ReloadCommand, prior.CommandRevision = " echo reload ", 7
	previous := []domaincatalog.ReleaseTarget{{ServiceID: "service", WorkloadName: "frontend", VM: &prior}}
	actor := domainidentity.Principal{Roles: []string{"admin"}}
	permissions := catalogPermissions(appaccess.PermVirtualizationVMAccessUpdate)
	inputs := []domaincatalog.ReleaseTargetInput{target}
	require.NoError(t, enforceVMCommandEditPermissions(t.Context(), nil, actor, previous, inputs))
	require.Equal(t, 7, inputs[0].VM.CommandRevision)
	inputs[0].VM.ReloadCommand = ""
	require.ErrorIs(t, enforceVMCommandEditPermissions(t.Context(), nil, actor, previous, inputs), apperrors.ErrAccessDenied)
	require.NoError(t, enforceVMCommandEditPermissions(t.Context(), permissions, actor, previous, inputs))
	require.Equal(t, 8, inputs[0].VM.CommandRevision)
	prior.CommandRevision = math.MaxInt
	require.ErrorIs(t, enforceVMCommandEditPermissions(t.Context(), permissions, actor, previous, inputs), apperrors.ErrConflict)
}

func TestApplicationEnvironmentVMTargetCommandAuthorization(t *testing.T) {
	for _, tt := range []struct {
		name         string
		create       bool
		granted      bool
		omitTargets  bool
		command      string
		wantRevision int
		wantDenied   bool
	}{
		{name: "plain create", create: true, wantRevision: 1},
		{name: "command create denied", create: true, command: "echo reload", wantDenied: true},
		{name: "command create starts at one", create: true, granted: true, command: "echo reload", wantRevision: 1},
		{name: "ordinary update preserves revision", command: "echo reload", wantRevision: 7},
		{name: "command change denied", command: "echo restart", wantDenied: true},
		{name: "command removal denied", wantDenied: true},
		{name: "granted command change bumps revision", granted: true, command: "echo restart", wantRevision: 8},
		{name: "binding-only update", omitTargets: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testVMTargetCommandAuthorization(t, tt.create, tt.granted, tt.omitTargets, tt.command, tt.wantRevision, tt.wantDenied)
		})
	}
}

func testVMTargetCommandAuthorization(t *testing.T, create, granted, omitTargets bool, command string, wantRevision int, wantDenied bool) {
	t.Helper()
	ctx := t.Context()
	actor := domainidentity.Principal{Roles: []string{"admin"}}
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	stored := vmCatalogTarget()
	stored.VM.CommandRevision, stored.VM.ReloadCommand = 7, "echo reload"
	repo := &vmCatalogRepo{stubCatalogRepository: stubCatalogRepository{applicationEnvironments: map[string]domaincatalog.ApplicationEnvironment{
		"binding": {ID: "binding", ApplicationID: "app", EnvironmentID: "dev", UpdatedAt: now, Targets: []domaincatalog.ReleaseTarget{{
			ID: stored.ID, ExecutorKind: stored.ExecutorKind, TargetKind: stored.TargetKind, VM: stored.VM,
		}}},
	}}}
	keys := []string{
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
	}
	if granted {
		keys = append(keys, appaccess.PermVirtualizationVMAccessUpdate)
	}
	service := New(repo, nil, nil, catalogPermissions(keys...), nil, nil)
	input := domaincatalog.ApplicationEnvironmentInput{ApplicationID: "app", EnvironmentID: "dev"}
	if !omitTargets {
		target := vmCatalogTarget()
		target.VM.WaveSize, target.VM.ReloadCommand = 2, command
		if !create || command != "" {
			target.VM.CommandRevision = 999
		}
		input.Targets = []domaincatalog.ReleaseTargetInput{target}
	}
	var err error
	if create {
		_, err = service.CreateApplicationEnvironment(ctx, actor, input)
	} else {
		_, err = service.UpdateApplicationEnvironment(ctx, actor, "binding", input)
	}
	if wantDenied {
		require.ErrorIs(t, err, apperrors.ErrAccessDenied)
		require.Empty(t, repo.writes)
		return
	}
	require.NoError(t, err)
	require.Len(t, repo.writes, 1)
	if omitTargets {
		require.Nil(t, repo.writes[0].Targets)
		require.Zero(t, stored.VM.KeepReleases)
		return
	}
	require.Equal(t, wantRevision, repo.writes[0].Targets[0].VM.CommandRevision)
	require.Equal(t, 2, repo.writes[0].Targets[0].VM.WaveSize)
	if !create {
		require.Equal(t, &now, repo.writes[0].ExpectedUpdatedAt)
	}
}

func vmCatalogTarget() domaincatalog.ReleaseTargetInput {
	return domaincatalog.ReleaseTargetInput{
		ID: "target", TargetKind: "vm_host", ExecutorKind: "vm_package", VM: &sohaapi.VMDeliveryConfiguration{
			VMIDs: []string{"vm-1"}, DeployDir: "/opt/soha/frontend", TransportMode: sohaapi.VMDeliveryConfigurationTransportModeAuto,
		},
	}
}

type vmCatalogRepo struct {
	stubCatalogRepository
	writes []domaincatalog.ApplicationEnvironmentInput
}

func (r *vmCatalogRepo) CreateApplicationEnvironment(_ context.Context, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	r.writes = append(r.writes, input)
	return domaincatalog.ApplicationEnvironment{}, nil
}

func (r *vmCatalogRepo) UpdateApplicationEnvironment(_ context.Context, _ string, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	r.writes = append(r.writes, input)
	return domaincatalog.ApplicationEnvironment{}, nil
}
