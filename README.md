# GAIA infrastructure

[![Infrastructure validation on master](https://github.com/gaia-framework/gaia-infrastructure/actions/workflows/validate.yml/badge.svg?branch=master)](https://github.com/gaia-framework/gaia-infrastructure/actions/workflows/validate.yml) [![SonarQube Cloud Quality Gate](https://sonarcloud.io/api/project_badges/measure?project=gaia-framework_gaia-infrastructure&metric=alert_status)](https://sonarcloud.io/dashboard?id=gaia-framework_gaia-infrastructure)

Use this repository to provision GAIA infrastructure on Azure or deploy GAIA to Kubernetes from Git.

## Start here

| I want to… | First steps |
| --- | --- |
| **Run GAIA on one machine** | Run the web app, API, PostgreSQL and Redis on a host you control, such as a Mac mini or Linux server. Follow the [single-host Docker Compose guide](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/self-hosted.md). |
| **Try Kubernetes locally** | With Docker, Terraform and `kubectl`, [create a disposable kind cluster](terraform/local/stacks/kind/README.md). Once its node shows `Ready`, [deploy the four-service GAIA workload](gitops/local/README.md). The cluster guide includes teardown. No cloud account is required. |
| **Deploy to Azure or an existing Kubernetes cluster** | For Azure App Service or AKS, [choose an Azure stack](terraform/azure/README.md). If you already have a cluster, start with the [Argo CD workload guide](gitops/README.md). To manage overlays in your own deployment repository, follow the [operator walkthrough](gitops/operator-overlays.md). |

Contributing a change? Open your PR against `develop`. See [Contributing](CONTRIBUTING.md).

## Deployment guides

Pin a [stable infrastructure release](https://github.com/gaia-framework/gaia-infrastructure/releases) for your deployment. Stock GAIA uses the framework’s backend and web images. An application built with GAIA packages supplies its own image, configuration and migration command. Both can use the same infrastructure. For Yarn, Docker, Compose and Helm, see [Choose how to run GAIA](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/run-gaia.md).

| Goal | Start here |
| --- | --- |
| Give GAIA an enrolled VM, offer private Azure Computers, or prepare a workspace execution cluster | [Computers GitOps examples](gitops/examples/computers/README.md) |
| Run stock GAIA on one machine | Follow the framework’s [single-host Compose guide](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/self-hosted.md). |
| Run web, API and PostgreSQL on Azure App Service | [App Service and PostgreSQL](terraform/azure/stacks/appservice-postgres/README.md) |
| Run a workload on existing Kubernetes, including local Kubernetes | [GitOps with Argo CD](gitops/README.md) |
| Provision a disposable local Kubernetes lab and install Argo CD | [Terraform kind cluster](terraform/local/stacks/kind/README.md) and [Argo CD release](terraform/kubernetes/stacks/argocd/README.md) |
| Pull private charts on AKS and automate public TLS | [Argo bootstrap and certificate setup](gitops/bootstrap/README.md) |
| Provision AKS, optionally with an Azure gateway | [AKS and ingress](terraform/azure/stacks/aks/README.md) |
| Connect GAIA to Azure Managed Redis | [Create or attach a cache](terraform/azure/stacks/services/managed-redis.md) for a standalone backend or distributed workers. |
| Store uploads across API and worker replicas | [Configure shared application storage](terraform/azure/application-storage.md). |
| Run external live-voice workers or monitor a Kubernetes deployment | [Live-voice workers](gitops/platform.md#external-live-voice-workers) · [Metrics and traces](gitops/platform.md#metrics-and-traces) |
| Provision individual Azure services | [Optional services](terraform/azure/stacks/services/README.md) |

Each directory under `terraform/azure/stacks` is a separate Terraform root with its own inputs, state and provider lock file. Each composes smaller [modules](terraform/azure/modules). To use one module in your own root, pin this repository to a reviewed Git tag or commit and use a Terraform Git source with the module’s subdirectory. A caller can supply its own resource group, names, tags and dependencies through the module inputs. Roots create a dedicated resource group. The Kubernetes workload manifests are independent of Azure. Future cloud modules and stacks can live under their respective provider directories.

### Before deploying to Azure

Use Terraform 1.8 or later and the Azure CLI. Select your subscription and verify your identity has permission to provision the selected resources and create the required scoped role assignments. The MQTT module also needs custom role definition permissions. Register the selected Azure resource providers and check regional quota before applying. The AzureRM configuration disables automatic provider registration.

For a shared Azure environment, [configure Azure Blob remote state](terraform/azure/remote-state.md) with restricted access, locking and recovery before the first apply.

### Deployment configuration and validation

Keep tfvars, state, saved plans, application credentials and kubeconfig outside your deployment Git repo. For a disposable rehearsal local state in a private work directory is sufficient. Terraform plans and state may contain passwords even when the CLI redacts them. Each stack can be validated offline after initialization with `terraform validate` and its plan tests with `terraform test`.

Supply images that your deployment can pull. Build your own or import a release you can access into the target registry. Pin the digest or lock a release tag against overwrites. GitOps manifests use example names and hosts. Copy them into your deployment repository and provide your own values there.

Deployment and acceptance testing have separate prerequisites. To verify a running example app, start with the [application approval test](tests/terratest/README.md#application-approval). For AKS, the [Go/Terratest gateway suite](tests/terratest/README.md) verifies both Azure gateway modes, WAF behavior and the app-owned approval tool. Terraform provisions the infrastructure, SQL prepares PostgreSQL, and Argo CD applies Kubernetes manifests.

Choose [Azure modules and stacks](terraform/azure/README.md), the [Terraform local Kubernetes lab](terraform/local/stacks/kind/README.md), or [Kubernetes platform options](gitops/platform.md). For an on-premises four-service Kubernetes example, follow the [local workload recipe](gitops/local/README.md). See [live validation](tests/README.md) for checks and teardown.
