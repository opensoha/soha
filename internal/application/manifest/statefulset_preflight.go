package manifest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"go.yaml.in/yaml/v3"
)

type statefulSetYAMLReader interface {
	GetStatefulSetYAML(context.Context, domainidentity.Principal, string, string, string) (domainresource.ResourceYAMLView, error)
}

type immutableStatefulSetSpec struct {
	ServiceName          string                `yaml:"serviceName"`
	PodManagementPolicy  string                `yaml:"podManagementPolicy"`
	Selector             statefulSetSelector   `yaml:"selector"`
	VolumeClaimTemplates []statefulSetTemplate `yaml:"volumeClaimTemplates"`
}

type statefulSetSelector struct {
	MatchLabels      map[string]string         `yaml:"matchLabels"`
	MatchExpressions []statefulSetSelectorTerm `yaml:"matchExpressions"`
}

type statefulSetSelectorTerm struct {
	Key, Operator string
	Values        []string
}

type statefulSetTemplate struct {
	Metadata struct {
		Name        string
		Labels      map[string]string
		Annotations map[string]string
	}
	Spec map[string]any
}

func ValidateStatefulSetImmutableFields(liveDoc, renderedDoc string) error {
	rendered, err := decodeStatefulSetImmutableSpec(renderedDoc)
	if err != nil || strings.TrimSpace(liveDoc) == "" {
		return err
	}
	live, err := decodeStatefulSetImmutableSpec(liveDoc)
	if err != nil {
		return err
	}
	for _, field := range []struct {
		name          string
		live, desired any
	}{
		{"spec.volumeClaimTemplates", live.VolumeClaimTemplates, rendered.VolumeClaimTemplates},
		{"spec.serviceName", live.ServiceName, rendered.ServiceName},
		{"spec.podManagementPolicy", live.PodManagementPolicy, rendered.PodManagementPolicy},
		{"spec.selector", live.Selector, rendered.Selector},
	} {
		if !reflect.DeepEqual(field.live, field.desired) {
			return apperrors.NewBusiness(apperrors.ErrConflict, "statefulset_immutable_field",
				"The existing StatefulSet's "+field.name+" field is immutable.",
				"现有 StatefulSet 的 "+field.name+" 字段不可变更。")
		}
	}
	return nil
}

func decodeStatefulSetImmutableSpec(content string) (*immutableStatefulSetSpec, error) {
	var document struct {
		Kind string
		Spec *immutableStatefulSetSpec
	}
	decoder := yaml.NewDecoder(strings.NewReader(content))
	if err := decoder.Decode(&document); err != nil || document.Kind != "StatefulSet" || document.Spec == nil {
		return nil, fmt.Errorf("%w: expected a valid StatefulSet YAML document with a spec", apperrors.ErrInvalidArgument)
	}
	var extra yaml.Node
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return nil, fmt.Errorf("%w: expected a single StatefulSet YAML document", apperrors.ErrInvalidArgument)
	}
	spec := document.Spec
	if spec.PodManagementPolicy == "" {
		spec.PodManagementPolicy = "OrderedReady"
	}
	normalizeStatefulSetSelector(&spec.Selector)
	for i := range spec.VolumeClaimTemplates {
		normalizeStatefulSetClaim(&spec.VolumeClaimTemplates[i])
	}
	if len(spec.VolumeClaimTemplates) == 0 {
		spec.VolumeClaimTemplates = nil
	}
	return spec, nil
}

func normalizeStatefulSetSelector(selector *statefulSetSelector) {
	if len(selector.MatchLabels) == 0 {
		selector.MatchLabels = nil
	}
	if len(selector.MatchExpressions) == 0 {
		selector.MatchExpressions = nil
	}
	for i := range selector.MatchExpressions {
		term := &selector.MatchExpressions[i]
		slices.Sort(term.Values)
		if len(term.Values) == 0 {
			term.Values = nil
		}
	}
	slices.SortFunc(selector.MatchExpressions, func(left, right statefulSetSelectorTerm) int {
		if compared := strings.Compare(left.Key, right.Key); compared != 0 {
			return compared
		}
		if compared := strings.Compare(left.Operator, right.Operator); compared != 0 {
			return compared
		}
		return slices.Compare(left.Values, right.Values)
	})
}

func normalizeStatefulSetClaim(claim *statefulSetTemplate) {
	if len(claim.Metadata.Labels) == 0 {
		claim.Metadata.Labels = nil
	}
	if len(claim.Metadata.Annotations) == 0 {
		claim.Metadata.Annotations = nil
	}
	if claim.Spec == nil {
		claim.Spec = make(map[string]any)
	}
	removeNullClaimFields(claim.Spec)
	if claim.Spec["volumeMode"] == nil {
		claim.Spec["volumeMode"] = "Filesystem"
	}
	if modes, ok := claim.Spec["accessModes"].([]any); ok {
		slices.SortFunc(modes, func(left, right any) int {
			return strings.Compare(fmt.Sprint(left), fmt.Sprint(right))
		})
	}
	resources, _ := claim.Spec["resources"].(map[string]any)
	for _, key := range []string{"requests", "limits"} {
		quantities, _ := resources[key].(map[string]any)
		for name, value := range quantities {
			quantities[name] = canonicalStatefulSetQuantity(value)
		}
	}
}

func removeNullClaimFields(value any) {
	switch fields := value.(type) {
	case map[string]any:
		for name, field := range fields {
			if field == nil {
				delete(fields, name)
			} else {
				removeNullClaimFields(field)
			}
		}
	case []any:
		for _, field := range fields {
			removeNullClaimFields(field)
		}
	}
}

var statefulSetQuantity = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+))([eE][+-]?[0-9]{1,2}|[KMGTPE]i|[numkMGTPE]?)$`)

func canonicalStatefulSetQuantity(value any) any {
	text := fmt.Sprint(value)
	parts := statefulSetQuantity.FindStringSubmatch(text)
	if parts == nil || len(text) > 128 {
		return value
	}
	number, suffix := parts[1], parts[2]
	if len(suffix) == 2 && suffix[1] == 'i' {
		quantity, _ := new(big.Rat).SetString(number)
		power := 10 * (1 + strings.IndexByte("KMGTPE", suffix[0]))
		return quantity.Mul(quantity, big.NewRat(1<<power, 1)).RatString()
	}
	if len(suffix) == 1 {
		exponent := map[string]string{"n": "-9", "u": "-6", "m": "-3", "k": "3", "M": "6", "G": "9", "T": "12", "P": "15", "E": "18"}
		suffix = "e" + exponent[suffix]
	}
	if quantity, ok := new(big.Rat).SetString(number + suffix); ok {
		return quantity.RatString()
	}
	return value
}

func (s *DeclarativeService) validateStatefulSetPreflight(ctx context.Context, principal domainidentity.Principal, binding domainmanifest.EnvironmentBinding, documents []domainmanifest.RenderedDocument) error {
	reader, available := s.rootResources.(statefulSetYAMLReader)
	if !available {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for _, document := range documents {
		if document.APIVersion != "apps/v1" || document.Kind != "StatefulSet" {
			continue
		}
		namespace := document.Namespace
		if namespace == "" {
			namespace = binding.Namespace
		}
		live, err := reader.GetStatefulSetYAML(ctx, principal, binding.ClusterID, namespace, document.Name)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return err
		}
		if errors.Is(err, apperrors.ErrNotFound) {
			live.Content = ""
		}
		if err := ValidateStatefulSetImmutableFields(live.Content, document.Content); err != nil {
			return err
		}
	}
	return nil
}
