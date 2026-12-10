package extensions

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/kyma-project/cli.v3/internal/clierror"
	"github.com/kyma-project/cli.v3/internal/cmdcommon"
	"github.com/kyma-project/cli.v3/internal/extensions/builtins"
	"github.com/kyma-project/cli.v3/internal/extensions/errors"
	"github.com/kyma-project/cli.v3/internal/extensions/parameters"
	"github.com/kyma-project/cli.v3/internal/extensions/types"
	"github.com/kyma-project/cli.v3/internal/kube"
	kubefake "github.com/kyma-project/cli.v3/internal/kube/fake"
	"github.com/kyma-project/cli.v3/internal/out"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var (
	testExtension = types.Extension{
		Config: map[string]interface{}{
			"resource": map[string]interface{}{
				"apiVersion": "v1",
				"kind":       "ConfigMap",
			},
		},
		Metadata: types.Metadata{
			Name:            "resource",
			Description:     "manage resources",
			DescriptionLong: "use to manage resources",
		},
		SubCommands: []types.Extension{
			{
				Metadata: types.Metadata{
					Name: "create",
				},
				Action: "action-1",
			},
			{
				Metadata: types.Metadata{
					Name: "delete",
				},
				Action: "action-2",
			},
		},
	}

	testGVK = schema.GroupVersionKind{
		Group:   "test.kyma-project.io",
		Version: "v1",
		Kind:    "Test",
	}

	testActionsMap = types.ActionsMap{
		"action-1": &mockAction{},
		"action-2": &mockAction{},
	}
)

// clientWithReadyModule returns a fake kube client whose module CR list
// contains a resource in the Ready state, so the backing module is considered
// ready and its command group is shown.
func clientWithReadyModule() kube.Client {
	list := &unstructured.UnstructuredList{Items: []unstructured.Unstructured{
		{Object: map[string]interface{}{
			"status": map[string]interface{}{"state": "Ready"},
		}},
	}}
	return &kubefake.KubeClient{
		TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{ReturnListObjs: list},
	}
}

// clientWithAbsentModule returns a fake kube client whose module CR list fails
// with NotFound, so the backing module is considered not ready.
func clientWithAbsentModule() kube.Client {
	return &kubefake.KubeClient{
		TestRootlessDynamicInterface: &kubefake.RootlessDynamicClient{
			ReturnErr: apierrors.NewNotFound(schema.GroupResource{}, "tests"),
		},
	}
}

func Test_NewBuilder(t *testing.T) {
	t.Run("loads built-in extensions without touching the cluster", func(t *testing.T) {
		b := NewBuilder(&cmdcommon.KymaConfig{Ctx: context.Background()})

		require.Empty(t, b.extensionsErrors)
		// the two shipped modules: serverless (function) and docker-registry (registry)
		require.Len(t, b.builtins, 2)

		names := []string{b.builtins[0].Extension.Metadata.Name, b.builtins[1].Extension.Metadata.Name}
		require.ElementsMatch(t, []string{"function", "registry"}, names)
	})
}

func Test_Build_visibility(t *testing.T) {
	t.Run("adds command group when backing module is present", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			kymaConfig: fixKymaConfig(clientWithReadyModule()),
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
			},
		}

		b.Build(cmd, testActionsMap)

		require.Empty(t, b.extensionsErrors)
		require.Len(t, cmd.Commands(), 1)
		require.Equal(t, "resource", cmd.Commands()[0].Name())
	})

	t.Run("hides command group when backing module is absent", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			kymaConfig: fixKymaConfig(clientWithAbsentModule()),
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
			},
		}

		b.Build(cmd, testActionsMap)

		require.Empty(t, b.extensionsErrors)
		require.Empty(t, cmd.Commands())
	})

	t.Run("hides everything and does not panic when there is no cluster client", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			kymaConfig: fixKymaConfigWithClientErr(errors.New("no kubeconfig")),
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
			},
		}

		require.NotPanics(t, func() {
			b.Build(cmd, testActionsMap)
		})
		require.Empty(t, cmd.Commands())
	})

	t.Run("hides everything and does not panic when kymaConfig is nil", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
			},
		}

		require.NotPanics(t, func() {
			b.Build(cmd, testActionsMap)
		})
		require.Empty(t, cmd.Commands())
	})
}

func Test_Build(t *testing.T) {
	t.Run("handle validation error", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			kymaConfig: fixKymaConfig(clientWithReadyModule()),
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
				{
					Extension: types.Extension{
						Metadata: types.Metadata{
							// missing name
						},
					},
					BackingGVK: testGVK,
				},
			},
		}

		b.Build(cmd, testActionsMap)

		require.Equal(t, []error{errors.New("failed to validate built-in extension '':\n  wrong .metadata: empty name")}, b.extensionsErrors)
		require.Len(t, cmd.Commands(), 1)
		require.Equal(t, "resource", cmd.Commands()[0].Name())
	})

	t.Run("handle duplicate error", func(t *testing.T) {
		cmd := &cobra.Command{}
		cmd.AddCommand(&cobra.Command{
			Use: "duplicate",
		})

		b := Builder{
			kymaConfig: fixKymaConfig(clientWithReadyModule()),
			builtins: []builtins.Builtin{
				{Extension: testExtension, BackingGVK: testGVK},
				{
					Extension: types.Extension{
						Metadata: types.Metadata{
							Name: "duplicate",
						},
					},
					BackingGVK: testGVK,
				},
			},
		}

		b.Build(cmd, testActionsMap)

		require.Equal(t, []error{errors.New("failed to add built-in extension 'duplicate': base command with name 'duplicate' already exists")}, b.extensionsErrors)
		require.Len(t, cmd.Commands(), 2)
		require.Equal(t, "resource", cmd.Commands()[1].Name())
	})

	t.Run("handle build command error", func(t *testing.T) {
		cmd := &cobra.Command{}
		b := Builder{
			kymaConfig: fixKymaConfig(clientWithReadyModule()),
			builtins: []builtins.Builtin{
				{
					Extension: types.Extension{
						Metadata: types.Metadata{
							Name: "create",
						},
						Action: "action-1",
						Flags: []types.Flag{
							{
								Name:         "test-flag",
								Type:         parameters.IntCustomType,
								DefaultValue: toPtr("WRONG VALUE"),
							},
						},
					},
					BackingGVK: testGVK,
				},
			},
		}

		b.Build(cmd, testActionsMap)

		require.Equal(t, []error{errors.New("failed to build built-in extension 'create':\n" +
			"  failed to build command 'create':\n" +
			"    flag 'test-flag' error: strconv.ParseInt: parsing \"WRONG VALUE\": invalid syntax")}, b.extensionsErrors)
		require.Empty(t, cmd.Commands())
	})
}

func Test_DisplayWarnings(t *testing.T) {
	t.Run("skip on no errors", func(t *testing.T) {
		buffer := bytes.NewBuffer([]byte{})
		b := Builder{
			printer:          out.NewToWriter(buffer),
			extensionsErrors: []error{},
		}

		b.DisplayWarnings()

		require.Equal(t, "", buffer.String())
	})

	t.Run("skip on excluded command", func(t *testing.T) {
		oldArgs := os.Args
		os.Args = append(os.Args, "help")
		defer func() { os.Args = oldArgs }()

		buffer := bytes.NewBuffer([]byte{})
		b := Builder{
			printer: out.NewToWriter(buffer),
			extensionsErrors: []error{
				errors.New("test error"),
			},
		}

		b.DisplayWarnings()

		require.Equal(t, "", buffer.String())
	})

	t.Run("display warning details", func(t *testing.T) {
		buffer := bytes.NewBuffer([]byte{})
		b := Builder{
			printer: out.NewToWriter(buffer),
			extensionsErrors: []error{
				errors.New("test error"),
			},
		}

		b.DisplayWarnings()

		require.Equal(t, "Extensions Warning:\ntest error\n\n", buffer.String())
	})
}

func Test_AddCmdPersistentFlags_deprecatedHiddenFlags(t *testing.T) {
	cmd := &cobra.Command{Use: "kyma"}
	AddCmdPersistentFlags(cmd)

	for _, name := range []string{"skip-extensions", "show-extensions-error"} {
		flag := cmd.PersistentFlags().Lookup(name)
		require.NotNil(t, flag, "flag %q must still be registered so existing invocations keep parsing", name)
		require.True(t, flag.Hidden, "flag %q must be hidden from help", name)
		require.NotEmpty(t, flag.Deprecated, "flag %q must be marked deprecated", name)
	}
}

func fixKymaConfig(client kube.Client) *cmdcommon.KymaConfig {
	return &cmdcommon.KymaConfig{
		Ctx:              context.Background(),
		KubeClientConfig: &fakeKubeClientConfig{kubeClient: client},
	}
}

func fixKymaConfigWithClientErr(err error) *cmdcommon.KymaConfig {
	return &cmdcommon.KymaConfig{
		Ctx:              context.Background(),
		KubeClientConfig: &fakeKubeClientConfig{err: err},
	}
}

type fakeKubeClientConfig struct {
	kubeClient kube.Client
	err        error
}

func (f *fakeKubeClientConfig) GetKubeClient() (kube.Client, error) {
	return f.kubeClient, f.err
}

func (f *fakeKubeClientConfig) GetKubeClientWithClierr() (kube.Client, clierror.Error) {
	// not implemented
	return nil, nil
}

func toPtr[T any](v T) *T {
	return &v
}
