package resource

import (
	"math"
	"sort"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	contractresource "github.com/opensoha/soha/contracts/resource"
)

type finOpsSamples struct{ cpu, memory []float64 }
type finOpsHistory struct {
	containers  map[string]finOpsSamples
	replicas    finOpsSamples
	ownerPoints int
}

func (history *finOpsHistory) merge(segment finOpsHistory) {
	for name, source := range segment.containers {
		target := history.containers[name]
		target.cpu = append(target.cpu, source.cpu...)
		target.memory = append(target.memory, source.memory...)
		history.containers[name] = target
	}
	history.replicas.cpu = append(history.replicas.cpu, segment.replicas.cpu...)
	history.replicas.memory = append(history.replicas.memory, segment.replicas.memory...)
	history.ownerPoints += segment.ownerPoints
}

type finOpsPodCoordinate struct{ name, uid string }
type finOpsMetricCoordinate struct {
	pod               finOpsPodCoordinate
	container, signal string
}

type finOpsSamplePoint struct {
	owners            map[string]string
	metrics           map[finOpsMetricCoordinate]float64
	observedReplicas  int
	replicaCountKnown bool
	invalid           bool
}

func finOpsSegment(series []monitoringRawSeries, expected map[string]struct{}, workloadUID, namespace string, window monitoringWindow, created time.Time, currentReplicas int32) finOpsHistory {
	var points [finOpsStepsPerDay]finOpsSamplePoint
	for _, item := range series {
		if item.Metric["namespace"] != namespace || item.Metric["workload_uid"] != workloadUID {
			continue
		}
		identity := finOpsPodCoordinate{name: item.Metric["pod"], uid: item.Metric["uid"]}
		signal := item.Metric[finOpsSignalLabel]
		if signal != "replicas" && (!finOpsNamePattern.MatchString(identity.name) || !contractresource.ValidWorkloadUID(identity.uid) ||
			(signal != "owner" && signal != "cpu" && signal != "memory")) {
			continue
		}
		for _, sample := range item.Values {
			index, value, valid := finOpsSample(sample, window, created)
			if valid {
				points[index].add(identity, item.Metric["container"], signal, value)
			}
		}
	}
	history := finOpsHistory{containers: make(map[string]finOpsSamples, len(expected))}
	for _, point := range points {
		if !point.invalid && len(point.owners) > 0 {
			history.ownerPoints++
			history.addPoint(point, expected, currentReplicas)
		}
	}
	return history
}

func finOpsSample(raw []any, window monitoringWindow, created time.Time) (int, float64, bool) {
	if len(raw) != 2 {
		return 0, 0, false
	}
	timestamp, ok := raw[0].(float64)
	if !ok || math.Trunc(timestamp) != timestamp || timestamp < float64(window.from.Unix()) || timestamp > float64(window.to.Unix()) {
		return 0, 0, false
	}
	seconds := int64(timestamp)
	offset := seconds - window.from.Unix()
	if offset%int64(window.step) != 0 || time.Unix(seconds, 0).Before(created) {
		return 0, 0, false
	}
	value, valid := asPrometheusFloat(raw[1])
	return int(offset / int64(window.step)), value, valid && value >= 0 && !math.IsInf(value, 0) && !math.IsNaN(value)
}

func (point *finOpsSamplePoint) add(pod finOpsPodCoordinate, container, signal string, value float64) {
	if signal == "replicas" {
		if math.Trunc(value) != value || value >= 1<<31 || (point.replicaCountKnown && int(value) != point.observedReplicas) {
			point.invalid = true
			return
		}
		point.observedReplicas, point.replicaCountKnown = int(value), true
		return
	}
	if signal == "owner" {
		if value != 1 {
			return
		}
		if point.owners == nil {
			point.owners = map[string]string{}
		}
		if uid, exists := point.owners[pod.name]; exists && uid != pod.uid {
			point.invalid = true
		}
		point.owners[pod.name] = pod.uid
		return
	}
	if container == "" || container == "POD" {
		return
	}
	if point.metrics == nil {
		point.metrics = map[finOpsMetricCoordinate]float64{}
	}
	coordinate := finOpsMetricCoordinate{pod: pod, container: container, signal: signal}
	if previous, exists := point.metrics[coordinate]; exists && previous != value {
		point.invalid = true
	}
	point.metrics[coordinate] = value
}

type finOpsPointSignal struct {
	count int
	max   float64
}

func (history *finOpsHistory) addPoint(point finOpsSamplePoint, expected map[string]struct{}, currentReplicas int32) {
	cpu, memory := map[string]finOpsPointSignal{}, map[string]finOpsPointSignal{}
	var cpuTotal, memoryTotal float64
	for key, value := range point.metrics {
		if point.owners[key.pod.name] != key.pod.uid {
			continue
		}
		if key.signal == "cpu" {
			cpuTotal += value
			addFinOpsPointSignal(cpu, key.container, value)
		} else {
			memoryTotal += value
			addFinOpsPointSignal(memory, key.container, value)
		}
	}
	ownerCount := len(point.owners)
	completeCPU := currentReplicas > 0 && point.replicaCountKnown && point.observedReplicas == ownerCount && ownerCount >= int(currentReplicas) && len(expected) > 0
	completeMemory := completeCPU
	for name := range expected {
		current := history.containers[name]
		if cpu[name].count == ownerCount {
			current.cpu = append(current.cpu, cpu[name].max)
		} else {
			completeCPU = false
		}
		if memory[name].count == ownerCount {
			current.memory = append(current.memory, memory[name].max)
		} else {
			completeMemory = false
		}
		history.containers[name] = current
	}
	// Skip aggregate samples if the historical container set differs from the current template.
	if completeCPU && completeMemory && len(cpu) == len(memory) && len(cpu) == len(expected) &&
		!math.IsInf(cpuTotal, 0) && !math.IsInf(memoryTotal, 0) {
		history.replicas.cpu = append(history.replicas.cpu, cpuTotal)
		history.replicas.memory = append(history.replicas.memory, memoryTotal)
	}
}

func addFinOpsPointSignal(signals map[string]finOpsPointSignal, name string, value float64) {
	previous := signals[name]
	previous.count++
	previous.max = max(previous.max, value)
	signals[name] = previous
}

func populateFinOpsSignals(view *sohaapi.KubernetesWorkloadFinOps, history finOpsHistory) {
	for index := range view.Containers {
		container := &view.Containers[index]
		samples := history.containers[container.Name]
		populateFinOpsSignal(&container.CPU, samples.cpu, 0.95)
		populateFinOpsSignal(&container.Memory, samples.memory, 0.99)
	}
}

func populateFinOpsSignal(output *sohaapi.KubernetesFinOpsResourceSignal, samples []float64, percentile float64) {
	coverage := finOpsCoverage(samples)
	output.Coverage = &coverage
	if len(samples) == 0 {
		reason := "metric_missing"
		output.Reason = &reason
		return
	}
	if coverage < finOpsMinimumCoverage {
		reason := "insufficient_coverage"
		output.Reason = &reason
		return
	}
	observed := finOpsPercentile(samples, percentile)
	output.Percentile = &observed
	suggested := max(1, math.Ceil(observed*finOpsHeadroom))
	if output.Request == nil || *output.Request == 0 {
		reason := "current_request_missing"
		output.Reason = &reason
		return
	}
	if suggested > *output.Request*(1-finOpsReductionFloor) {
		reason := "no_material_reduction"
		output.Reason = &reason
		return
	}
	release := *output.Request - suggested
	reduction := release / *output.Request
	output.SuggestedRequest, output.EstimatedRelease, output.ReductionFraction = &suggested, &release, &reduction
}

func finOpsCoverage(samples []float64) float64 {
	return float64(len(samples)) / float64(finOpsSampleCount)
}

func finOpsPercentile(samples []float64, percentile float64) float64 {
	sort.Float64s(samples)
	return samples[int(math.Ceil(float64(len(samples))*percentile))-1]
}
