# Deploy through Argo CD

Start with [Deploy your own overlay](operator-overlays.md) for a worked example of vendoring, customizing and rendering a deployment.

Keep environment overlays in your own deployment repository and point Argo CD there. To contribute a reusable fix, create a branch from upstream `main` in a separate clone of your fork, commit the fix with example values, and open a pull request against `gaia-framework/gaia-infrastructure`.

Use an existing Kubernetes cluster with Argo CD, an appropriate default StorageClass, and a Git repository Argo can read. Local Kubernetes needs no Azure account. Pin images to digests and use a read-only deploy credential for private Git.

1. Create a dedicated workload namespace. Create the `gaia-env` Secret through your secret manager or `kubectl create secret generic gaia-env --from-env-file=/private/backend.env -n gaia`. Set GAIA's keys, allowed origins, application storage, database and authentication for the chosen image. A single-instance evaluation of the example can use `DATABASE_TYPE=sqlite`, `SQLITE_FILENAME=/app/data/gaia.sqlite`, `REDIS_ENABLED=false` and combined, standalone operation. Use PostgreSQL and the application's distributed configuration before adding replicas.
2. **Consumer image** — copy [example-app](example-app) into your deployment repo at `gitops/example-app`. Append this top-level block to the existing `kustomization.yaml`. Keep `name` as written so Kustomize matches the image in the base Deployment. Set `newName` to your published image repository and `digest` to its actual registry digest.

   ```yaml
   images:
     - name: registry.example.com/gaia/example-app
       newName: registry.example.com/my-team/my-assistant
       digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
   ```

   From your deployment repo, run `kubectl kustomize gitops/example-app`. Check that the `api` container’s `image` is your repository followed by `@sha256:` and your digest. Give the cluster pull access through an image pull Secret or a registry-enabled node identity. The Deployment runs a non-root Node process with persistent data. Check your image’s working directory and start command.

3. **Stock image** — copy or vendor the framework’s `charts/gaia-backend` and its sibling chart dependencies into your deployment repo. Supply `values-selfhost.yaml` with `fullnameOverride: gaia`, `envSecretName: gaia-env`, your image repository and digest, storage and any registry pull Secret. The [Helm Application](argocd/workload.yaml) expects that layout.
4. Set the Git URL and namespace in [project.yaml](argocd/project.yaml) and the selected [consumer](argocd/example-app.yaml) or [stock](argocd/workload.yaml) Application. Set `targetRevision` to your release commit, or a branch you explicitly want Argo to follow. Apply the AppProject and then the Application. Wait for **Synced / Healthy** and ready pods. For an existing namespace choose resource names that do not collide with its other Applications.
5. Test via your HTTPS endpoint or `kubectl -n gaia port-forward --address 127.0.0.1 service/gaia 3001:3001`. The consumer approval probe takes the API origin and the exact first-party web origin configured on the backend. A passed receipt verifies that the extension in your specific image ran. In a disposable installation, scale the Deployment down once and verify Argo restores one ready replica and your conversation persists.
6. For teardown remove the Argo Applications first to stop reconciliation. If using non-cascading deletion, remove their owned workload or the dedicated test namespace explicitly. Deleting the PVC can remove the backing disk. Keep any shared Argo installation and its other namespaces.

Azure ingress has two independently selectable [gateway overlays](overlays). Each takes its hostname and resource identifiers from a nonsecret settings file. The [AKS guide](../terraform/azure/stacks/aks/README.md) describes the Azure resources, controller ownership, TLS and cleanup order.

For hostname inputs, local ingress, Key Vault, WAF, backend TLS and availability, see [Kubernetes platform options](platform.md).

The [gateway examples](examples/README.md) compose those options for BYO and managed Azure gateways. For an operator publishing the stock chart to a private registry, the [private OCI Helm example](examples/private-helm) uses separate chart and workload credentials.

To verify that a local controller can deploy to AKS and repair drift on the remote cluster, follow the [remote Argo reconciliation rehearsal](../tests/live/managed-redis.md#local-argo-cd-managing-remote-aks).
