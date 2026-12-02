# Disposable local Kubernetes with Terraform

Use this root to create a named Kubernetes-in-Docker lab on a workstation. It provisions the cluster and kubeconfig. Argo CD or Helm owns the application. It works without a cloud account. You need a working Docker engine, a supported 64-bit Terraform executable and enough disk for the Kubernetes node and application images.

In a private working copy of this directory, run:

```sh
umask 077
export KUBECONFIG="$PWD/gaia-lab.kubeconfig"
terraform init -lockfile=readonly
terraform plan -var='cluster_name=gaia-lab' -var="kubeconfig_path=$KUBECONFIG" -out=create.plan
terraform apply create.plan
kubectl --context kind-gaia-lab get nodes
```

The default cluster has one control-plane node. For scheduling and worker-failure tests, add `-var='worker_count=2'` to the plan for a new three-node lab. The workers share the workstation and Docker engine. Test machine or storage failures on the infrastructure you intend to operate. The [on-demand Terraform test](../../../../tests/README.md#live-acceptance) creates a separate cluster and tears it down automatically.

Choose a new name and a dedicated kubeconfig path. Keep state private because the provider stores cluster credentials in state. Follow the [GitOps guide](../../../../gitops/README.md) to deploy a consumer image or the stock chart. An existing on-premises cluster can start directly at that guide. See the [platform recipes](../../../../gitops/platform.md) for an ingress with TLS and local Secrets. A host, VM or bare-metal Kubernetes installation has its own storage, networking and backup requirements.

To remove this lab, use the same private directory and variable values. Plan with `-destroy -out=destroy.plan`, inspect the plan, then run `terraform apply destroy.plan`. Verify the node container is gone and Terraform state is empty. Destroying the lab removes its local persistent volumes.

For a single always-on machine running the stock web app, API, PostgreSQL and Redis, use the framework's self-hosted Compose deployment. It already defines those four services and persistent volumes. Use this Kubernetes option when you actually want to operate Kubernetes or rehearse GitOps.
