package manifest

import (
	"context"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"

	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindocument "github.com/opensoha/soha/internal/domain/deliverydocument"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type GitOpsDocumentValidator interface {
	ParseGitOpsApplication(domainmanifest.RenderedDocument) (domainmanifest.GitOpsApplicationSpec, error)
	ValidateGitOpsResources(domainmanifest.RenderedDocument, []domainmanifest.RenderedDocument) error
}

func (s *DeclarativeService) resolveGitOpsValidator() (GitOpsDocumentValidator, error) {
	if !isNilGitOpsDependency(s.gitOps) {
		return s.gitOps, nil
	}
	if validator, ok := s.renderer.(GitOpsDocumentValidator); ok && !isNilGitOpsDependency(validator) {
		return validator, nil
	}
	return nil, fmt.Errorf("%w: GitOps document validator is unavailable", apperrors.ErrUnsupportedOperation)
}

func isNilGitOpsDependency(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

func (s *DeclarativeService) gitOpsApplication(documents []domainmanifest.RenderedDocument) (*domainmanifest.RenderedDocument, domainmanifest.GitOpsApplicationSpec, error) {
	for i := range documents {
		document := documents[i]
		if document.APIVersion != "argoproj.io/v1alpha1" || document.Kind != "Application" {
			continue
		}
		if len(documents) != 1 {
			return nil, domainmanifest.GitOpsApplicationSpec{}, fmt.Errorf("%w: GitOps requires one Application root", apperrors.ErrInvalidArgument)
		}
		validator, err := s.resolveGitOpsValidator()
		if err != nil {
			return nil, domainmanifest.GitOpsApplicationSpec{}, err
		}
		spec, err := validator.ParseGitOpsApplication(document)
		if err != nil {
			return nil, domainmanifest.GitOpsApplicationSpec{}, err
		}
		return &document, spec, nil
	}
	return nil, domainmanifest.GitOpsApplicationSpec{}, nil
}

func (s *DeclarativeService) gitOpsRepository(ctx context.Context, app domainapp.App, spec domainmanifest.GitOpsApplicationSpec) (domainapp.SourceRepository, error) {
	if spec.RepositoryID == "" || !slices.Contains(app.RepositoryIDs, spec.RepositoryID) || s.sources == nil {
		return domainapp.SourceRepository{}, fmt.Errorf("%w: GitOps repository must be registered to this application", apperrors.ErrAccessDenied)
	}
	repository, err := s.sources.GetRepository(ctx, spec.RepositoryID)
	if err != nil {
		return repository, err
	}
	if repository.ID != spec.RepositoryID || repository.URL != spec.RepoURL {
		return repository, fmt.Errorf("%w: GitOps repository URL does not match the registered repository", apperrors.ErrConflict)
	}
	return repository, nil
}

func (s *DeclarativeService) freezeGitOpsDocuments(ctx context.Context, app domainapp.App, binding domainmanifest.EnvironmentBinding, documents []domainmanifest.RenderedDocument) ([]domainmanifest.RenderedDocument, error) {
	appDoc, spec, err := s.gitOpsApplication(documents)
	if err != nil || appDoc == nil {
		return nil, err
	}
	repository, err := s.gitOpsRepository(ctx, app, spec)
	if err != nil {
		return nil, err
	}
	if s.deliveryGit == nil {
		return nil, fmt.Errorf("%w: GitOps source reader is unavailable", apperrors.ErrInvalidArgument)
	}
	source, err := s.deliveryGit.ReadDeliveryDocuments(ctx, repository, domaindocument.Source{
		RepositoryID: repository.ID, RefType: "commit", RefValue: spec.TargetRevision, Path: spec.Path,
		IncludePatterns: []string{"*.yaml", "*.yml", "*.json", "**/*.yaml", "**/*.yml", "**/*.json"},
	})
	if err != nil {
		return nil, err
	}
	if source.ResolvedCommit != spec.TargetRevision {
		return nil, fmt.Errorf("%w: GitOps source commit changed", apperrors.ErrConflict)
	}
	files := make([]domainmanifest.File, 0, len(source.Files))
	for _, file := range source.Files {
		name := path.Base(file.Path)
		if name == ".argocd-source.yaml" || strings.HasPrefix(name, ".argocd-source-") {
			return nil, fmt.Errorf("%w: GitOps source override files would bypass frozen Application inputs", apperrors.ErrInvalidArgument)
		}
		files = append(files, domainmanifest.File{Path: file.Path, Content: file.Content})
	}
	options := &domainmanifest.KustomizeOptions{}
	for _, image := range spec.KustomizeImages {
		name, parsedImage, parseErr := resourceruntime.ParseArgoImageOverride(image)
		if parseErr != nil {
			return nil, parseErr
		}
		repoName, digest, _ := strings.Cut(parsedImage, "@")
		options.Images = append(options.Images, domainmanifest.KustomizeImage{Name: name, NewName: repoName, Digest: digest})
	}
	rendered, err := s.renderer.Render(ctx, domainmanifest.Package{Renderer: domainmanifest.RendererKustomize}, domainmanifest.EnvironmentBinding{Namespace: binding.Namespace, Kustomize: options}, files, 1)
	if err != nil {
		return nil, err
	}
	validator, err := s.resolveGitOpsValidator()
	if err != nil {
		return nil, err
	}
	if err := validator.ValidateGitOpsResources(*appDoc, rendered.Documents); err != nil {
		return nil, err
	}
	return rendered.Documents, nil
}

func (s *DeclarativeService) validateGitOpsSnapshot(ctx context.Context, app domainapp.App, snapshot domainmanifest.DeliverySnapshot) error {
	appDoc, spec, err := s.gitOpsApplication(snapshot.Documents)
	if err != nil {
		return err
	}
	if appDoc == nil {
		if len(snapshot.GitOpsDocuments) != 0 {
			return fmt.Errorf("%w: GitOps children require an Application root", apperrors.ErrInvalidArgument)
		}
		return nil
	}
	if _, err := s.gitOpsRepository(ctx, app, spec); err != nil {
		return err
	}
	validator, err := s.resolveGitOpsValidator()
	if err != nil {
		return err
	}
	return validator.ValidateGitOpsResources(*appDoc, snapshot.GitOpsDocuments)
}
