package bootstrap

import (
	"context"

	appaieval "github.com/opensoha/soha/internal/application/aieval"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appwork "github.com/opensoha/soha/internal/application/work"
	domainmesh "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type workEvalDatasetAdapter struct {
	evals *appaieval.Service
}

func (a workEvalDatasetAdapter) PutDataset(ctx context.Context, spec appwork.EvaluationDatasetSpec) error {
	samples := make([]appaieval.DatasetSample, 0, len(spec.Samples))
	for _, s := range spec.Samples {
		samples = append(samples, appaieval.DatasetSample{
			ID:              s.ID,
			Input:           s.Input,
			ExpectedFacts:   s.ExpectedFacts,
			ExpectedSources: s.ExpectedSources,
		})
	}
	return a.evals.PutDataset(ctx, appaieval.Dataset{
		SchemaVersion: "opensoha.dev/evaluation-dataset/v1",
		ID:            spec.ID,
		Name:          spec.Name,
		Version:       spec.Version,
		Samples:       samples,
		CreatedAt:     spec.CreatedAt,
	})
}

type workSkillMeshAdapter struct {
	mesh *appmesh.Service
}

func (a workSkillMeshAdapter) CreateSkillDraft(ctx context.Context, principal domainidentity.Principal, title, body string) (string, error) {
	asset, err := a.mesh.Create(ctx, principal, domainmesh.AssetInput{
		Kind:  domainmesh.KindSkill,
		Title: title,
		Body:  body,
	})
	if err != nil {
		return "", err
	}
	return asset.ID, nil
}

func wireWorkB3Adapters(workSvc *appwork.Service, evalSvc *appaieval.Service, meshSvc *appmesh.Service) {
	if workSvc == nil {
		return
	}
	if evalSvc != nil {
		workSvc.SetEvaluationDatasetPort(workEvalDatasetAdapter{evals: evalSvc})
	}
	if meshSvc != nil {
		workSvc.SetSkillMeshPort(workSkillMeshAdapter{mesh: meshSvc})
	}
}
