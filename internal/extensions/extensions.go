package extensions

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/kyma-project/cli.v3/internal/cmdcommon"
	"github.com/kyma-project/cli.v3/internal/extensions/builtins"
	"github.com/kyma-project/cli.v3/internal/extensions/errors"
	"github.com/kyma-project/cli.v3/internal/extensions/types"
	"github.com/kyma-project/cli.v3/internal/kube"
	"github.com/kyma-project/cli.v3/internal/out"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type Builder struct {
	kymaConfig       *cmdcommon.KymaConfig
	builtins         []builtins.Builtin
	extensionsErrors []error
	printer          *out.Printer
}

func NewBuilder(kymaConfig *cmdcommon.KymaConfig) *Builder {
	config := &Builder{
		kymaConfig: kymaConfig,
		printer:    out.Default,
	}

	// Extensions are no longer fetched from the target cluster (see issue #2983).
	// They are shipped as built-in commands compiled into the CLI instead. The
	// cluster-sourced loader is retained below, unused, so re-enabling it later
	// with a proper trust model is a contained change.
	builtins, parseErrors := builtins.Load()
	config.builtins = builtins
	config.extensionsErrors = append(config.extensionsErrors, parseErrors...)

	return config
}

func AddCmdPersistentFlags(cmd *cobra.Command) {
	// these flags are not operational. it's only to print the help description, and the help cobra with validation
	_ = cmd.PersistentFlags().Bool("skip-extensions", false, "Skips fetching extensions from the target Kyma environment")
	_ = cmd.PersistentFlags().Bool("show-extensions-error", false, "Prints a possible error when fetching extensions fails")
	// The flags are being retired. Keep them registered so existing invocations
	// (for example in CI pipelines) keep parsing without error, but hide them
	// from help and warn when they are used.
	_ = cmd.PersistentFlags().MarkDeprecated("skip-extensions", "it will be removed in a future release")
	_ = cmd.PersistentFlags().MarkDeprecated("show-extensions-error", "it will be removed in a future release")
}

func (b *Builder) DisplayWarnings() {
	if isSubRootCommandUsed("help", "completion", "version") {
		// skip if one of restricted flags is used
		return
	}

	if len(b.extensionsErrors) > 0 {
		b.printer.Errfln("Extensions Warning:\n%s\n", errors.NewList(b.extensionsErrors...).Error())
	}
}

// Build composes the built-in extension commands and adds them to parentCmd.
// A command group is only added when its backing module is installed and usable
// on the target cluster, detected by the module custom resource reporting a
// Ready or Warning state. The check is defensive: when there is no cluster, the
// cluster is unreachable, or the module/Kyma CRDs are absent, no built-in
// commands are added and the CLI never fails or panics.
func (b *Builder) Build(parentCmd *cobra.Command, availableActions types.ActionsMap) {
	// Best-effort client. Any error means we cannot talk to a cluster, so no
	// module can be detected as ready and no built-in command is shown.
	client := b.kubeClient()

	for _, ext := range b.builtins {
		if !builtins.IsModuleReady(b.context(), client, ext.BackingGVK) {
			// backing module not installed or not usable - hide this command group
			continue
		}

		// validate
		err := ext.Extension.Validate()
		if err != nil {
			b.extensionsErrors = append(b.extensionsErrors,
				errors.Wrapf(err, "failed to validate built-in extension '%s'", ext.Extension.Metadata.Name))
			continue
		}

		// build final commands tree
		command, err := buildCommand(ext.Extension, availableActions)
		if err != nil {
			b.extensionsErrors = append(b.extensionsErrors,
				errors.Wrapf(err, "failed to build built-in extension '%s'", ext.Extension.Metadata.Name))
			continue
		}

		// check command duplicates
		if hasCommand(parentCmd, command) {
			b.extensionsErrors = append(b.extensionsErrors,
				errors.Newf("failed to add built-in extension '%s': base command with name '%s' already exists",
					ext.Extension.Metadata.Name, command.Name()))
			continue
		}

		// append extension command
		parentCmd.AddCommand(command)
	}
}

func (b *Builder) kubeClient() kube.Client {
	if b.kymaConfig == nil {
		return nil
	}

	client, err := b.kymaConfig.GetKubeClient()
	if err != nil {
		return nil
	}

	return client
}

func (b *Builder) context() context.Context {
	if b.kymaConfig == nil {
		return context.Background()
	}

	return b.kymaConfig.Ctx
}

func hasCommand(base *cobra.Command, cmd *cobra.Command) bool {
	cmds := base.Commands()
	for i := range cmds {
		if cmds[i].Name() == cmd.Name() {
			return true
		}
	}

	return false
}

// loadCommandExtensionsFromCluster, listCommandExtenionConfigMaps and
// parseRequiredField are retained (currently unused) so cluster-sourced
// extensibility can be re-enabled later with a proper trust model as a contained
// change, not a rewrite (see issue #2983).
//
//nolint:unused // retained for a future contained revert (#2983)
func loadCommandExtensionsFromCluster(ctx context.Context, clientConfig cmdcommon.KubeClientConfig) ([]types.ConfigmapCommandExtension, error) {
	var cms, cmsError = listCommandExtenionConfigMaps(ctx, clientConfig)
	if cmsError != nil {
		return nil, cmsError
	}

	extensions := []types.ConfigmapCommandExtension{}
	var parseErrors []error
	for _, cm := range cms.Items {
		commandExtension, err := parseRequiredField[types.Extension](cm.Data, types.ExtensionCMDataKey)
		if err != nil {
			parseErrors = append(parseErrors,
				errors.Wrapf(err, "failed to parse configmap '%s/%s'", cm.GetNamespace(), cm.GetName()))
			continue
		}

		if slices.ContainsFunc(extensions, func(e types.ConfigmapCommandExtension) bool {
			return e.Extension.Metadata.Name == commandExtension.Metadata.Name
		}) {
			parseErrors = append(parseErrors,
				errors.Newf("failed to validate configmap '%s/%s': extension with name '%s' already exists",
					cm.GetNamespace(), cm.GetName(), commandExtension.Metadata.Name))
			continue
		}

		extensions = append(extensions, types.ConfigmapCommandExtension{
			ConfigMapName:      cm.GetName(),
			ConfigMapNamespace: cm.GetNamespace(),
			Extension:          *commandExtension,
		})
	}

	return extensions, errors.NewList(parseErrors...)
}

//nolint:unused // retained for a future contained revert (#2983)
func listCommandExtenionConfigMaps(ctx context.Context, clientConfig cmdcommon.KubeClientConfig) (*v1.ConfigMapList, error) {
	client, clientErr := clientConfig.GetKubeClient()
	if clientErr != nil {
		return nil, clientErr
	}

	labelSelector := fmt.Sprintf("%s==%s", types.ExtensionCMLabelKey, types.ExtensionCMLabelValue)
	cms, err := client.Static().CoreV1().ConfigMaps("").List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to load ConfigMaps from cluster with label %s", labelSelector)
	}

	return cms, nil
}

//nolint:unused // retained for a future contained revert (#2983)
func parseRequiredField[T any](cmData map[string]string, cmKey string) (*T, error) {
	dataBytes, ok := cmData[cmKey]
	if !ok {
		return nil, errors.Newf("missing .data.%s field", cmKey)
	}

	var data T
	err := yaml.Unmarshal([]byte(dataBytes), &data)
	return &data, err
}

// checks if one of given args is on the 2 possition of os.Args (first sub-command)
func isSubRootCommandUsed(args ...string) bool {
	for _, arg := range args {
		if slices.Contains(os.Args, arg) {
			return true
		}
	}

	return false
}
