# kyma alpha kubeconfig

Manages access to the Kyma cluster.

## Synopsis

Use this command to manage access to the Kyma cluster

```bash
kyma alpha kubeconfig <command> [flags]
```

## Available Commands

```text
  generate - Generate kubeconfig with a Service Account-based or oidc tokens
```

## Flags

```text
      --context string      The name of the kubeconfig context to use
  -h, --help                Help for the command
      --kubeconfig string   Path to the Kyma kubeconfig file
```

## See also

* [kyma alpha](kyma_alpha.md)                                         - Groups command prototypes for which the API may still change
* [kyma alpha kubeconfig generate](kyma_alpha_kubeconfig_generate.md) - Generate kubeconfig with a Service Account-based or oidc tokens
