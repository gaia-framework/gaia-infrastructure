# Choose a gateway overlay

To configure native and Temporal workflow execution on your existing GAIA release, see [workflow runtime profiles](workflows/README.md).

| Starting overlay | Azure owner | Kubernetes configuration |
| --- | --- | --- |
| [byo-waf](byo-waf) | Terraform provisions the gateway and frontend. | Gateway, route and WAF binding |
| [managed-waf](managed-waf) | The ALB controller provisions the gateway. | ApplicationLoadBalancer, Gateway, route and WAF binding |
| [byo-https](byo-https) or [managed-https](managed-https) | Same ownership as the corresponding WAF overlay. | Adds cert-manager edge certificates and routes to a TLS backend |

For end-to-end TLS, pair the HTTPS gateway with [consumer-tls](consumer-tls) or an application that already serves HTTPS with a matching trust policy. Each mode uses a separate edge Secret. Supply the namespaced issuers and trust material described in [platform options](../platform.md).

In your deployment repository, vendor the selected directories at a reviewed revision. Edit the selected gateway's `gitops/overlays/<mode>/settings.env`, the matching `gitops/examples/<mode>-waf/waf.env` and, if used, `gitops/examples/consumer-tls/settings.env`. The sample hostnames are placeholders. The replacements in each Kustomization read its own inputs while rendering. If you reference a remote base directly, apply patches to the final resources in your outer overlay. Changing only a generated ConfigMap after a base has rendered does not rerun its replacements.

Render with `kubectl kustomize` and inspect the listener, HTTPRoute, certificate names and service port before syncing. Select a base gateway from [overlays](../overlays) when you do not need WAF.

The [platform guide](../platform.md) covers Key Vault via ESO or CSI, HPA, PDB, local ingress and Argo project permissions. Install the matching controllers first. Kubernetes resources that bind a WAF policy or mount secrets refer to Azure resources and identities that your platform team provisions.
