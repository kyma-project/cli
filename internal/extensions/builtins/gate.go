package builtins

import (
	"context"

	"github.com/kyma-project/cli.v3/internal/kube"
	"github.com/kyma-project/cli.v3/internal/kube/rootlessdynamic"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// readyStates are the module CR states in which the backing module is
// considered installed and usable, so its built-in command group is shown.
// The state enum (Ready, Processing, Warning, Error, Deleting) is shared by the
// Serverless and DockerRegistry module CRs; "Warning" is included because the
// module is still installed and its commands are usable even when it reports a
// non-fatal problem.
var readyStates = map[string]bool{
	"Ready":   true,
	"Warning": true,
}

// isModuleReady reports whether the backing module identified by gvk is
// installed and usable on the target cluster, used as the signal to show the
// related built-in command group. It is true only when at least one custom
// resource of that kind reports a `.status.state` of "Ready" or "Warning".
//
// The check is intentionally defensive: it must never fail the CLI or panic,
// even when the cluster is unreachable or the module/Kyma CRDs are not
// installed. A nil client, any error while listing, no resources, or a resource
// without a readable state are all treated as "module not ready", so the
// built-in command group is simply not shown.
//
// Listing uses the dynamic client, which resolves the CRD via discovery and
// needs no resource name: if the CRD is not served the list returns an error,
// which is treated as "not ready".
func IsModuleReady(ctx context.Context, client kube.Client, gvk schema.GroupVersionKind) bool {
	if client == nil {
		return false
	}

	rootless := client.RootlessDynamic()
	if rootless == nil {
		return false
	}

	resource := &unstructured.Unstructured{}
	resource.SetGroupVersionKind(gvk)

	list, err := rootless.List(ctx, resource, &rootlessdynamic.ListOptions{
		AllNamespaces: true,
	})
	if err != nil || list == nil {
		return false
	}

	for i := range list.Items {
		state, found, err := unstructured.NestedString(list.Items[i].Object, "status", "state")
		if err != nil || !found {
			continue
		}

		if readyStates[state] {
			return true
		}
	}

	return false
}
