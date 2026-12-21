# Bootstrap Argo CD and Azure gateways

For local Kubernetes, follow the [Terraform Argo CD installation](../../terraform/kubernetes/stacks/argocd/README.md). For AKS, this recipe installs Argo CD Core and gives its repo-server a federated identity for pulling private Helm charts. Use a dedicated cluster or coordinate with its platform administrator. An existing Argo CD installation can adopt the repo-server labels, service account annotation and repository Secret separately. Keep one owner for each Argo installation, controller and CRD.

### Identity and controllers

1. In the [AKS stack](../../terraform/azure/stacks/aks) select a gateway mode if needed and set `argocd_registry_reader = { identity_name = "chart-reader" }`. Terraform binds the cluster OIDC issuer and the repo-server's exact namespace and service account to a managed identity and grants it the [pull role for the selected registry](../../terraform/azure/registry.md). Use a registry containing only charts/images that identity may read. The kubelet has its own identity for pulling workload images.
2. Copy the GitOps files to your trusted deployment repository. Set `clientId` in [argocd-azure/settings.env](argocd-azure/settings.env) from the Terraform output `argocd_registry_reader_client_id`. Set `chartRepository` to the host from `terraform output -raw registry` followed by your chart prefix, e.g. `registry.example.com/charts`. For Private Link, verify that the repo-server resolves the registry and regional data hosts to their private addresses. Keep the project name and URL consistent with your workload AppProject and Application. The repository Secret holds configuration only. The pod receives a short-lived federated token. The examples target namespace `argocd` and service account `argocd-repo-server`. If you customize either, change both the Kubernetes manifests and Terraform subject.
3. Select the intended context explicitly and install the pinned Argo CD Core manifests.

```sh
kubectl --context "$CONTEXT" create namespace argocd
kubectl --context "$CONTEXT" apply --server-side -k gitops/bootstrap/argocd-azure
kubectl --context "$CONTEXT" -n argocd rollout status deploy/argocd-repo-server
```

If you only need registry access, continue with the [private Helm chart](../examples/private-helm). The chart source must match the repository and project configured above.

### Optional gateway controllers

For a cluster with a gateway mode enabled, set `controllerClientId` in [controllers/settings.env](controllers/settings.env) from `terraform output -raw controller_client_id`. Sync the Gateway API before installing controllers.

```sh
kubectl --context "$CONTEXT" apply -f gitops/bootstrap/controllers/project.yaml -f gitops/bootstrap/controllers/gateway-api.yaml
kubectl --context "$CONTEXT" -n argocd wait application/gateway-api --for=jsonpath='{.status.sync.status}'=Synced --timeout=10m
kubectl --context "$CONTEXT" apply -k gitops/bootstrap/controllers
kubectl --context "$CONTEXT" -n argocd get applications
```

Wait for the selected controllers to report Synced and Healthy before installing their custom resources. The full example installs the ALB controller, cert-manager and External Secrets. For a smaller installation remove unneeded Applications and their Kustomize replacements together. Own cluster-wide controller changes from a trusted platform repository. Use a separate workload AppProject restricted to its chart repository and namespace. Argo CD Core uses Kubernetes authentication and provides no public admin endpoint.

### Public HTTPS

Use [BYO staging](../examples/byo-public) or [managed staging](../examples/managed-public) for the initial issuance. Configure the selected gateway overlay's `settings.env` with your public hostname, namespace and Azure identifiers. Create its workload namespace, deploy your application and point a public DNS record at the hostname reported in the Gateway's `status.addresses`. Allow public HTTP on port 80 for the ACME challenge and HTTPS on 443 for the application. The challenge listener accepts routes from the gateway's own namespace. GAIA's application route attaches only to the HTTPS listener. Keep any WAF or proxy rules compatible with the challenge path.

Apply your staging overlay. On a fresh installation, wait for `kubectl -n "$NAMESPACE" wait certificate/gaia-public-edge --for=jsonpath='{.status.revision}'=1 --timeout=20m` and check its Ready condition and the associated Order's valid status. A temporary self-signed certificate can make the listener available before ACME finishes. The staging CA verifies control of the DNS name. Browsers trust the certificate after promotion to production.

Change the **same gateway Application** to [BYO production](../examples/byo-production) or [managed production](../examples/managed-production). The production overlay selects a distinct Issuer and ACME account, triggering reissuance into the same gateway TLS Secret. Check the issuer, certificate revision, hostname, publicly trusted chain and application response. Leave port 80 reachable for automatic renewal. To rehearse rollover on a disposable hostname, use `cmctl renew -n "$NAMESPACE" gaia-public-edge`, wait for a higher revision and confirm the gateway serves the new leaf. Observe the CA's production issuance limits. Spaces that cannot expose HTTP-01 should configure their own DNS-01 issuer with scoped DNS permissions.

On teardown, remove the gateway and applications before removing their controllers or identities. A managed Azure gateway has a controller-owned Azure lifecycle. Wait for its deletion before destroying the cluster. Remove any operator-owned public DNS record when retiring its endpoint.
