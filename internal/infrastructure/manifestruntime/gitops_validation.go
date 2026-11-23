package manifestruntime

import (
	"encoding/json"
	"fmt"

	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (*Renderer) ParseGitOpsApplication(document domainmanifest.RenderedDocument) (domainmanifest.GitOpsApplicationSpec, error) {
	object, err := decodeGitOpsUnstructured(document)
	if err != nil {
		return domainmanifest.GitOpsApplicationSpec{}, err
	}
	if err := resourceruntime.ValidateArgoApplication(object); err != nil {
		return domainmanifest.GitOpsApplicationSpec{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	repoURL, _, _ := unstructured.NestedString(object.Object, "spec", "source", "repoURL")
	targetRevision, _, _ := unstructured.NestedString(object.Object, "spec", "source", "targetRevision")
	sourcePath, _, _ := unstructured.NestedString(object.Object, "spec", "source", "path")
	images, _, _ := unstructured.NestedStringSlice(object.Object, "spec", "source", "kustomize", "images")
	return domainmanifest.GitOpsApplicationSpec{
		RepositoryID:    object.GetAnnotations()["delivery.soha.io/repository-id"],
		RepoURL:         repoURL,
		TargetRevision:  targetRevision,
		Path:            sourcePath,
		KustomizeImages: images,
	}, nil
}

func (*Renderer) ValidateGitOpsResources(appDoc domainmanifest.RenderedDocument, documents []domainmanifest.RenderedDocument) error {
	application, err := decodeGitOpsUnstructured(appDoc)
	if err != nil {
		return err
	}
	resources := make([]*unstructured.Unstructured, 0, len(documents))
	for _, document := range documents {
		object, decodeErr := decodeGitOpsUnstructured(document)
		if decodeErr != nil {
			return decodeErr
		}
		if object.GetAPIVersion() != document.APIVersion || object.GetKind() != document.Kind || object.GetNamespace() != document.Namespace || object.GetName() != document.Name {
			return fmt.Errorf("%w: GitOps child identity does not match the frozen document", apperrors.ErrInvalidArgument)
		}
		resources = append(resources, object)
	}
	if err := resourceruntime.ValidateArgoResources(application, resources); err != nil {
		return fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	return nil
}

func decodeGitOpsUnstructured(document domainmanifest.RenderedDocument) (*unstructured.Unstructured, error) {
	object := &unstructured.Unstructured{}
	if err := json.Unmarshal([]byte(document.Content), &object.Object); err != nil {
		return nil, err
	}
	return object, nil
}
