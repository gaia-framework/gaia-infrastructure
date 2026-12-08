# Install Argo CD on an existing Kubernetes cluster

This Terraform root installs a pinned Argo CD Helm release. The same root accepts a [Terraform-created local kind cluster](../../../local/stacks/kind/README.md) or an operator-managed cluster with a working kubeconfig. It requires network access to the Helm repository and container images. The UI service stays internal.

For GAIA workflows, select the runtime values on your workload Application. Self-hosting Temporal adds a separate Application and scoped project. [Workflow GitOps examples](../../../../gitops/examples/workflows)

Run from this directory with private state and an operator-owned variables file.

```hcl
kubeconfig_path = "/absolute/path/to/lab.kubeconfig"
context         = "kind-gaia-lab"
```

```sh
terraform init -lockfile=readonly
terraform plan -var-file="$VARS" -out=create.plan
terraform apply create.plan
kubectl --context "$CONTEXT" --kubeconfig "$KUBECONFIG" -n argocd get deployments,statefulsets
```

Use the [local workload guide](../../../../gitops/local/README.md) to supply your own images, runtime Secrets and persistent storage. Argo can then own the workload and its dependencies in Git. Keep the cluster and release in separate states so the Helm provider connects to an existing API during planning and destruction. Uninstall workload Applications and their resources before destroying the release. Destroy the kind cluster last. An existing Argo installation should use its own upgrade process.

On a retained cluster, the chart intentionally preserves the Argo CD CRDs during uninstall. Removing a CRD deletes all objects of that type across the cluster. The disposable lifecycle test removes them when it destroys its own cluster.

### Test the complete local lifecycle

With Docker running, create a separate test variables file containing `cluster_name` (a fresh name) and `kubeconfig_path` (an absolute path that does not exist). Point `VARS` to the absolute path of that file and set `KUBECONFIG` to the same kubeconfig path used in it. The [native test](../../../../tests/terraform/local-argocd/tests/lifecycle.tftest.hcl) creates a real kind cluster, passes its context and kubeconfig to the Helm provider, installs Argo CD and tears both down. Its own provider lock includes kind. The operator root only installs the Helm provider.

```sh
# From the repository root
terraform -chdir=tests/terraform/local-argocd init -lockfile=readonly
terraform -chdir=tests/terraform/local-argocd test -var-file="$VARS"
```
