variable "aks_cluster_name" { type = string }
variable "location" { type = string }
variable "resource_group_name" { type = string }
variable "dns_prefix" { type = string }
variable "kubernetes_version" {
  type    = string
  default = null
}
variable "sku_tier" { default = "Free" }

variable "node_pool_name" { default = "default" }
variable "node_count" {
  type    = number
  default = null
}
variable "node_vm_size" { type = string }
variable "os_disk_size_gb" { default = 128 }
variable "auto_scaling_enabled" { default = false }
variable "min_count" { default = 1 }
variable "max_count" { default = 1 }
variable "aks_subnet_id" { type = string }

variable "network_plugin" { default = "azure" }
variable "network_policy" { default = null }
variable "dns_service_ip" { default = "10.2.0.10" }
variable "service_cidr" { default = "10.2.0.0/24" }

variable "outbound_type" { default = "loadBalancer" }

variable "tags" {
  type    = map(string)
  default = {}
}

variable "user_node_pools" {
  description = "List of user node pools"
  type = list(object({
    name                 = string
    vm_size              = string
    node_count           = optional(number)
    os_disk_size_gb      = number
    auto_scaling_enabled = bool
    min_count            = optional(number)
    max_count            = optional(number)
    max_pods             = number
    pod_max_pid          = optional(number)
    pod_sandboxing       = optional(bool, false)
    zones                = optional(list(string))
  }))
  default = []
}

variable "max_pods" {
  description = "The maximum number of pods that can run on each node."
  type        = number
  default     = 30
}

variable "identity_id" {
  type = string
}
variable "node_resource_group" {
  type = string
}
variable "authorized_cidrs" {
  type = list(string)
}
variable "enable_secrets_store_csi" {
  type    = bool
  default = false
}
