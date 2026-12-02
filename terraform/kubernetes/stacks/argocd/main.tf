terraform {
  required_version = ">= 1.8"
  required_providers {
    helm = { source = "hashicorp/helm", version = "= 3.3.0" }
  }
}

variable "kubeconfig_path" {
  description = "Path to the kubeconfig for the target Kubernetes cluster."
  type        = string
}
variable "context" {
  description = "Explicit Kubernetes context in the supplied kubeconfig."
  type        = string
}
variable "namespace" {
  type    = string
  default = "argocd"
}

provider "helm" {
  kubernetes = {
    config_path    = abspath(pathexpand(var.kubeconfig_path))
    config_context = var.context
  }
}

resource "helm_release" "argocd" {
  name             = "argocd"
  namespace        = var.namespace
  create_namespace = true
  repository       = "https://argoproj.github.io/argo-helm"
  chart            = "argo-cd"
  version          = "10.2.1"
  atomic           = true
  timeout          = 600
  values = [yamlencode({
    dex           = { enabled = false }
    notifications = { enabled = false }
    server        = { service = { type = "ClusterIP" } }
  })]
}
