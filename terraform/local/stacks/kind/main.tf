terraform {
  required_version = ">= 1.8"
  required_providers {
    kind = { source = "tehcyx/kind", version = "= 0.11.0" }
  }
}
variable "cluster_name" { type = string }
variable "kubeconfig_path" {
  type        = string
  description = "Dedicated absolute output path on this host."
}
variable "node_image" {
  type    = string
  default = "kindest/node:v1.36.1"
}
variable "worker_count" {
  type        = number
  default     = 0
  description = "Additional Docker worker nodes for multi-node rehearsals."
  validation {
    condition     = var.worker_count >= 0 && var.worker_count == floor(var.worker_count)
    error_message = "Worker count must be a non-negative integer."
  }
}
resource "kind_cluster" "gaia" {
  name            = var.cluster_name
  node_image      = var.node_image
  kubeconfig_path = abspath(pathexpand(var.kubeconfig_path))
  wait_for_ready  = true
  dynamic "kind_config" {
    for_each = var.worker_count > 0 ? [true] : []
    content {
      kind        = "Cluster"
      api_version = "kind.x-k8s.io/v1alpha4"
      node {
        role = "control-plane"
      }
      dynamic "node" {
        for_each = range(var.worker_count)
        content {
          role = "worker"
        }
      }
    }
  }
}
output "context" { value = "kind-${var.cluster_name}" }
