package builtins

import (
	"context"
	"testing"

	"github.com/kyma-project/cli.v3/internal/kube"
	kubefake "github.com/kyma-project/cli.v3/internal/kube/fake"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func Test_Load(t *testing.T) {
	builtins, errs := Load()

	require.Empty(t, errs)
	require.Len(t, builtins, 2)

	byName := map[string]Builtin{}
	for _, b := range builtins {
		byName[b.Extension.Metadata.Name] = b
	}

	t.Run("function built-in is valid and backed by the Serverless module CR", func(t *testing.T) {
		fn, ok := byName["function"]
		require.True(t, ok, "function built-in must be loaded")
		require.NoError(t, fn.Extension.Validate())
		require.Equal(t, schema.GroupVersionKind{
			Group:   "operator.kyma-project.io",
			Version: "v1alpha1",
			Kind:    "Serverless",
		}, fn.BackingGVK)
		require.NotEmpty(t, fn.Extension.SubCommands)
	})

	t.Run("registry built-in is valid and backed by the DockerRegistry module CR", func(t *testing.T) {
		reg, ok := byName["registry"]
		require.True(t, ok, "registry built-in must be loaded")
		require.NoError(t, reg.Extension.Validate())
		require.Equal(t, schema.GroupVersionKind{
			Group:   "operator.kyma-project.io",
			Version: "v1alpha1",
			Kind:    "DockerRegistry",
		}, reg.BackingGVK)
		require.NotEmpty(t, reg.Extension.SubCommands)
	})
}

// moduleCRListWithStates builds a fake module CR list where each item has the
// given .status.state value.
func moduleCRListWithStates(states ...string) *unstructured.UnstructuredList {
	list := &unstructured.UnstructuredList{}
	for _, state := range states {
		item := unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "operator.kyma-project.io/v1alpha1",
			"kind":       "Serverless",
			"status":     map[string]interface{}{"state": state},
		}}
		list.Items = append(list.Items, item)
	}
	return list
}

func Test_IsModuleReady(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "operator.kyma-project.io", Version: "v1alpha1", Kind: "Serverless"}
	ctx := context.Background()

	readyCases := map[string][]string{
		"single Ready":             {"Ready"},
		"single Warning":           {"Warning"},
		"one Ready among others":   {"Error", "Processing", "Ready"},
		"one Warning among others": {"Deleting", "Warning"},
	}
	for name, states := range readyCases {
		t.Run("ready: "+name, func(t *testing.T) {
			client := &kubefake.KubeClient{
				TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{
					ReturnListObjs: moduleCRListWithStates(states...),
				},
			}
			require.True(t, IsModuleReady(ctx, client, gvk))
		})
	}

	notReadyCases := map[string][]string{
		"no resources":         {},
		"only Processing":      {"Processing"},
		"only Error":           {"Error"},
		"only Deleting":        {"Deleting"},
		"error and processing": {"Error", "Processing"},
	}
	for name, states := range notReadyCases {
		t.Run("not ready: "+name, func(t *testing.T) {
			client := &kubefake.KubeClient{
				TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{
					ReturnListObjs: moduleCRListWithStates(states...),
				},
			}
			require.False(t, IsModuleReady(ctx, client, gvk))
		})
	}

	t.Run("not ready when resource has no status.state", func(t *testing.T) {
		list := &unstructured.UnstructuredList{Items: []unstructured.Unstructured{
			{Object: map[string]interface{}{
				"apiVersion": "operator.kyma-project.io/v1alpha1",
				"kind":       "Serverless",
			}},
		}}
		client := &kubefake.KubeClient{
			TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{ReturnListObjs: list},
		}
		require.False(t, IsModuleReady(ctx, client, gvk))
	})

	t.Run("not ready when the CRD is not served (list NotFound)", func(t *testing.T) {
		client := &kubefake.KubeClient{
			TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{
				ReturnErr: apierrors.NewNotFound(schema.GroupResource{}, "serverlesses"),
			},
		}
		require.False(t, IsModuleReady(ctx, client, gvk))
	})

	t.Run("not ready on any list error", func(t *testing.T) {
		client := &kubefake.KubeClient{
			TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{
				ReturnErr: apierrors.NewServiceUnavailable("boom"),
			},
		}
		require.False(t, IsModuleReady(ctx, client, gvk))
	})

	t.Run("not ready and no panic with nil client", func(t *testing.T) {
		require.NotPanics(t, func() {
			require.False(t, IsModuleReady(ctx, nil, gvk))
		})
	})

	t.Run("not ready and no panic with nil RootlessDynamic", func(t *testing.T) {
		var client kube.Client = &kubefake.KubeClient{TestRootlessDynamicInterface: nil}
		require.NotPanics(t, func() {
			require.False(t, IsModuleReady(ctx, client, gvk))
		})
	})
}
