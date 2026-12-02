# Sync a private OCI Helm chart

Push the packaged stock GAIA backend chart and its dependencies to your OCI registry. The Application uses the chart's distributed profile. Supply the pinned chart version, backend image repository and digest in an operator overlay. Match the chart repository in both the Application and AppProject. For an Argo Helm source, the repository is the registry host and chart directory without an `oci://` prefix.

Create the destination namespace, shared PostgreSQL, Redis and private object storage before sync. Bootstrap the runtime, signing and migration Secrets referenced by the Application. Grant the nodes image-pull access or configure the chart's `imagePullSecrets`. Argo's chart credential is separate from the kubelet's image-pull credential.

Have a platform administrator register the chart repository in Argo CD with type `helm`, OCI enabled and the project `gaia-helm`. Supply a read-only registry credential. For declarative management, reconcile a Secret in the Argo namespace with label `argocd.argoproj.io/secret-type: repository` and fields `type`, `url`, `enableOCI`, `project`, `username` and `password` through your secret manager. Use TLS with a trusted CA and restrict write access to the Argo namespace.

Review `kubectl kustomize <your-overlay>`, then apply it. Wait for the Application to become Synced and Healthy, verify migrations completed and run an authenticated GAIA request. If you rename the Application or set a Helm release name, update the HPA-managed Deployment name under `ignoreDifferences` to match the rendered chart.

## AKS workload identity

For a private Azure Container Registry, the [federated bootstrap](../../bootstrap/README.md) supplies the repo-server service account, pod label, registry role and repository Secret. Use the same chart URL and AppProject here. A short-lived operator login for publishing a chart and the kubelet identity for pulling images have separate permissions.
