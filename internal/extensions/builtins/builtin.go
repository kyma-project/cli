package builtins

import (
	_ "embed"

	"github.com/kyma-project/cli.v3/internal/extensions/types"
	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// This package ships the CLI extensions that are provided today by Kyma modules
// as built-in commands compiled into the CLI, instead of loading them from
// extension ConfigMaps on the target cluster (see issue #2983).
//
// Each YAML file below is a verbatim copy of the `kyma-commands.yaml` data key
// shipped by the corresponding module's CLI-extension ConfigMap:
//
//   - function.yaml  <- kyma-project/serverless
//     config/buildless-serverless/files/kyma-commands.yaml
//   - registry.yaml  <- kyma-project/docker-registry
//     config/docker-registry/files/kyma-commands.yaml
//
// When a module updates its extension definition, copy the new file here
// verbatim. The content must stay byte-for-byte identical to the source so the
// built-in commands behave exactly like the cluster-sourced ones did.

//go:embed function.yaml
var functionExtension []byte

//go:embed registry.yaml
var registryExtension []byte

// Builtin pairs a built-in extension definition with the GroupVersionKind of the
// custom resource whose presence on the cluster signals that the backing module
// is installed. The command group is only shown when this CRD is present.
type Builtin struct {
	// Extension is the parsed command-group definition.
	Extension types.Extension
	// BackingGVK identifies the module's own custom resource (the operator module
	// CR, for example Serverless or DockerRegistry). The command group is shown
	// only when at least one such resource reports a Ready or Warning state.
	BackingGVK schema.GroupVersionKind
}

// rawBuiltin couples an embedded YAML document with its backing GVK before parsing.
type rawBuiltin struct {
	data       []byte
	backingGVK schema.GroupVersionKind
}

// builtins is the authoritative list of built-in extensions and their backing
// module custom resources (the operator module CRs whose state signals that the
// module is installed and usable).
var builtins = []rawBuiltin{
	{
		data: functionExtension,
		backingGVK: schema.GroupVersionKind{
			Group:   "operator.kyma-project.io",
			Version: "v1alpha1",
			Kind:    "Serverless",
		},
	},
	{
		data: registryExtension,
		backingGVK: schema.GroupVersionKind{
			Group:   "operator.kyma-project.io",
			Version: "v1alpha1",
			Kind:    "DockerRegistry",
		},
	},
}

// Load parses every embedded extension definition. It returns the successfully
// parsed built-ins together with a list of parse errors (one per file that failed
// to unmarshal). A parse error for one file does not prevent the others from loading.
func Load() ([]Builtin, []error) {
	result := make([]Builtin, 0, len(builtins))
	var errs []error
	for _, b := range builtins {
		var extension types.Extension
		if err := yaml.Unmarshal(b.data, &extension); err != nil {
			errs = append(errs, err)
			continue
		}

		result = append(result, Builtin{
			Extension:  extension,
			BackingGVK: b.backingGVK,
		})
	}

	return result, errs
}
