# Deploy your own overlay

Use a deployment repository you control for each environment's manifests, hostnames, image digests and Argo CD Applications. This walkthrough uses an AKS gateway with a Terraform-owned Azure frontend. The same workflow works for the controller-managed gateway. For Kubernetes without Azure, start with the [local workload](local/README.md). The [Azure stack catalog](../terraform/azure/README.md) explains what each Terraform root provisions.

### How the two repositories fit together

Keep a checkout of `gaia-infrastructure` at a reviewed tag or commit. Create your own deployment repository alongside it. The directory names below are an example for one production environment with a consumer app and a BYO gateway.

```text
gaia-infrastructure/                       # Upstream checkout
my-gaia-deployment/                        # Git repository Argo CD reads
  vendor/gaia/REVISION                     # Upstream commit copied in step 1
  vendor/gaia/gitops/                      # Snapshot of the upstream manifests
  environments/production/app/kustomization.yaml
  environments/production/edge/kustomization.yaml
  argocd/                                  # Your configured AppProjects and Applications
```

**Provision the infrastructure.** If you use the supplied AKS stack, run Terraform from `gaia-infrastructure/terraform/azure/stacks/aks` with your private variables file and your own state backend. Record the nonsecret outputs your gateway needs in your deployment configuration. For example, BYO uses `byo_id` and `byo_frontend`. The [AKS guide](../terraform/azure/stacks/aks/README.md) lists the inputs for each mode. If you already operate a suitable cluster, start with the GitOps steps. If you maintain your own Terraform root, you can reference individual upstream modules by pinned Git source instead.

### 1. Record the upstream version

From your deployment repository, copy the reviewed GitOps tree, preserving its relative paths. This example assumes a separate local checkout of gaia-infrastructure at the release or commit you want.

```sh
INFRA_CHECKOUT=../gaia-infrastructure
mkdir -p vendor/gaia environments/production/app environments/production/edge argocd
git -C "$INFRA_CHECKOUT" rev-parse HEAD > vendor/gaia/REVISION
git -C "$INFRA_CHECKOUT" archive HEAD gitops | tar -x -C vendor/gaia
```

### 2. Supply your environment values

**Deploy the application.** For this layout, create `environments/production/app/kustomization.yaml` with the following base, then append the `images:` block from [step 2 of the workload guide](README.md). This reuses the vendored workload without making a second copy.

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../../vendor/gaia/gitops/example-app
```

Render it from your deployment repo with `kubectl kustomize environments/production/app`. In your workload Application, set `spec.source.repoURL` to **your deployment repository**, `targetRevision` to your chosen branch or commit, and `path` to `environments/production/app`. The edge Application watches `environments/production/edge` in the same repo. Once bootstrapped, Argo CD reads those committed files and their vendored bases directly from Git. It needs no access to your local infrastructure checkout.

For a single environment set `hostname`, `namespace`, `gatewayId` and `frontend` in the vendored [BYO settings](overlays/byo/settings.env). The ID and frontend come from your provisioned gateway. For controller ownership select the [managed settings](overlays/managed/settings.env) and its prerequisites. Keep a separate configured copy or explicit outer patches per environment. Kustomize applies replacements while building the inner overlay. Changing just its generated ConfigMap in an outer patch cannot update fields already copied into a Gateway or HTTPRoute.

Create `environments/production/edge/kustomization.yaml`:

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../../vendor/gaia/gitops/overlays/byo
```

For WAF or HTTPS, select one of the [composed examples](examples/README.md) and supply its additional settings. Deploy the application Service into the route's namespace. For a stock image or your own GAIA backend, follow the [workload guide](README.md). Deliver keys through your secret manager. The [platform guide](platform.md) covers Secret Store CSI, External Secrets, certificates, autoscaling and disruption budgets.

The [private MCP gateway](examples/mcp-gateway/README.md) composes with either Azure frontend and with a local consumer. Deploy the backend client and gateway identity before reconciling the application.

### 3. Render, review and sync

```sh
kubectl kustomize environments/production/edge > "$RENDERED_MANIFEST"
kubectl --context "$CONTEXT" diff -f "$RENDERED_MANIFEST"
```

Inspect the rendered listener hostname, route hostname, backend service and port, namespace and Azure references. Check that no example hostname, placeholder ID or unintended public route remains. With the prerequisite controllers installed, a diff exit code of 1 means Kubernetes found changes.

Copy the [platform AppProject](argocd/platform/project.yaml) and [edge Application](argocd/platform/gateway.yaml) into your deployment repo. Set the permitted Git URL and destination namespace in the AppProject. In the Application set the same URL and namespace, the desired branch or commit, and `spec.source.path: environments/production/edge`. Commit and push the overlay before asking Argo to sync it. Apply the AppProject first, then the Application, using your selected context. Check the Application is Synced and Healthy, inspect the Gateway's Programmed condition and the HTTPRoute's Accepted and ResolvedRefs conditions, then send an authenticated GAIA request through your hostname. The [live checks](../tests/README.md) exercise the application behind the route.

To adopt a newer upstream version, refresh the vendored snapshot on a branch in your deployment repo, reapply any settings you customized inside it, and review the rendered diff before merging. For a shared fix, open a separate pull request from a fork of `gaia-infrastructure` and bring the merged fix back through the same update process.

For updates, render and review the diff against the last deployed commit. Reverting an operator commit lets Argo restore the prior manifests. For retirement, remove routing resources in the ownership order from the [AKS guide](../terraform/azure/stacks/aks/README.md), then destroy only infrastructure your Terraform state owns.
