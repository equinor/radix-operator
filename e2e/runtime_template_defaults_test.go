package e2e

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

// TestComponentTemplateIncludesServerDefaults is a sanity check that the component runtime template in the
// radix-operator Helm chart already contains every default the API server applies to a Deployment pod template.
// If the API server adds a default that is missing from the template, controllerutil.CreateOrUpdate sees a
// difference and sends an Update on every sync. Add the reported fields to charts/radix-operator/files/*-base.yaml.
func TestComponentTemplateIncludesServerDefaults(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		componentName      = "web"
		serviceAccountName = "web-sa"
	)

	cm := &corev1.ConfigMap{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: "radix-system", Name: "radix-common-config"}, cm))
	var cfg struct {
		Runtime config.RuntimeConfig `json:"runtime"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(cm.Data["configYaml"]), &cfg))

	podTemplate, err := cfg.Runtime.ResolveTemplate(nil, config.ComponentTemplateSelector(), componentName)
	require.NoError(t, err)
	selector := map[string]string{"app": componentName}
	podTemplate.Labels = selector
	podTemplate.Spec.Containers[0].Image = "docker.io/nginx:latest"
	podTemplate.Spec.ServiceAccountName = serviceAccountName
	podTemplate.Spec.DeprecatedServiceAccount = serviceAccountName //nolint:staticcheck // mirrored by the API server, set by the operator

	desired := &appsv1.Deployment{
		Name: "server-defaults-sanity-check", Namespace: "default",
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Template: podTemplate,
		},
	}
	got := desired.DeepCopy()
	require.NoError(t, c.Create(t.Context(), got, client.DryRunAll))

	require.True(t, equality.Semantic.DeepEqual(desired.Spec.Template, got.Spec.Template),
		"the API server defaulted fields missing from the component template (-template +server):\n%s",
		cmp.Diff(desired.Spec.Template, got.Spec.Template))
}
