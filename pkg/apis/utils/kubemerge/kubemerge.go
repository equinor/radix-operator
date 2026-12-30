package kubemerge

import (
	// k8s types rely on v1 omitempty semantics; json/v2 drops empty structs like `emptyDir: {}`.
	"encoding/json"
	"errors"

	"github.com/tektoncd/pipeline/pkg/apis/pipeline/pod"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
)

// MergePodTemplate applies overlay onto base using Kubernetes strategic merge patch semantics.
//
// Merged (overlay wins on conflicts):
//   - containers, env, imagePullSecrets and volumes are merged by name
//   - ports are merged by containerPort, volumeMounts by mountPath
//   - maps such as labels, annotations and nodeSelector are merged by key
//   - fields not set in overlay keep their base value
//
// Not merged:
//   - atomic lists such as command, args and tolerations are replaced by overlay
//   - empty overlay values cannot clear base values
//   - setting env value does not remove a base valueFrom; both end up set
func MergePodTemplate(templates ...corev1.PodTemplateSpec) (corev1.PodTemplateSpec, error) {
	if len(templates) == 0 {
		return corev1.PodTemplateSpec{}, errors.New("no templates provided")
	}

	if len(templates) == 1 {
		return templates[0], nil
	}

	base := templates[0]
	for i := 1; i < len(templates); i++ {
		var err error
		base, err = mergeTwoPodTemplates(base, templates[i])
		if err != nil {
			return corev1.PodTemplateSpec{}, err
		}
	}
	return base, nil
}

// MergeTektonPodTemplate applies overlay onto base using the same semantics as MergePodTemplate,
// except that imagePullSecrets is atomic in the Tekton pod template and is replaced by overlay.
func MergeTektonPodTemplate(base, overlay pod.Template) (pod.Template, error) {
	overlay = *overlay.DeepCopy()
	keepBaseProjectedSources(base.Volumes, overlay.Volumes)
	return strategicMerge(base, overlay)
}

func mergeTwoPodTemplates(base, overlay corev1.PodTemplateSpec) (corev1.PodTemplateSpec, error) {
	overlay = *overlay.DeepCopy()

	// Fields without omitempty marshal nil as null, which deletes the base value.
	if overlay.Spec.Containers == nil {
		overlay.Spec.Containers = []corev1.Container{}
	}
	keepBaseProjectedSources(base.Spec.Volumes, overlay.Spec.Volumes)

	return strategicMerge(base, overlay)
}

func strategicMerge[T any](base, overlay T) (T, error) {
	var empty, got T

	original, err := json.Marshal(base)
	if err != nil {
		return empty, err
	}
	patch, err := json.Marshal(overlay)
	if err != nil {
		return empty, err
	}

	// dataStruct carries the patchStrategy/patchMergeKey schema for the merge.
	mergedJSON, err := strategicpatch.StrategicMergePatch(original, patch, empty)
	if err != nil {
		return empty, err
	}
	if err := json.Unmarshal(mergedJSON, &got); err != nil {
		return empty, err
	}
	return got, nil
}

// keepBaseProjectedSources sets unset projected.sources in overlay to the base sources.
// projected.sources is atomic, so an empty list would replace base.
func keepBaseProjectedSources(base, overlay []corev1.Volume) {
	for i, vol := range overlay {
		if vol.Projected != nil && vol.Projected.Sources == nil {
			overlay[i].Projected.Sources = projectedSources(base, vol.Name)
		}
	}
}

func projectedSources(volumes []corev1.Volume, volumeName string) []corev1.VolumeProjection {
	for _, vol := range volumes {
		if vol.Name == volumeName && vol.Projected != nil && vol.Projected.Sources != nil {
			return vol.Projected.Sources
		}
	}
	return []corev1.VolumeProjection{}
}
