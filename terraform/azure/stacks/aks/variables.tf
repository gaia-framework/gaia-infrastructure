variable "subscription_id" { type = string }

variable "workspace_node_pool" {
  description = "Optional Linux user pool for headless workspaces. Nodes become eligible after operator verification of their runtime and storage."
  type = object({
    name            = optional(string, "workspaces")
    vm_size         = string
    node_count      = optional(number, 1)
    os_disk_size_gb = optional(number, 128)
    max_pods        = optional(number, 30)
    pod_max_pid     = optional(number, 512)
    pod_sandboxing  = optional(bool, false)
    zones           = optional(list(string))
  })
  default = null
  validation {
    condition = var.workspace_node_pool == null ? true : (
      can(regex("^[a-z][a-z0-9]{0,11}$", var.workspace_node_pool.name))
      && var.workspace_node_pool.name != "default"
      && var.workspace_node_pool.node_count >= 1 && floor(var.workspace_node_pool.node_count) == var.workspace_node_pool.node_count
      && var.workspace_node_pool.pod_max_pid >= 1 && floor(var.workspace_node_pool.pod_max_pid) == var.workspace_node_pool.pod_max_pid
    )
    error_message = "Use a separate Linux node pool name, at least one node, and a positive per-pod process limit."
  }
}

variable "network_policy" {
  type        = string
  default     = null
  description = "Azure CNI network-policy engine. Required when workspace_node_pool is enabled. The workspace pool and MCP isolation examples use calico."
  validation {
    condition     = var.network_policy == null ? true : contains(["calico", "azure"], var.network_policy)
    error_message = "Choose calico or azure for this Azure CNI configuration."
  }
}

variable "suffix" {
  type = string
  validation {
    condition     = can(regex("^[a-z0-9]{8,14}$", var.suffix))
    error_message = "Supply a unique alphanumeric suffix of 8 to 14 characters."
  }
}

variable "operator_ip" { type = string }

variable "region" {
  type    = string
  default = "eastus2"
}

variable "names" {
  type = object({
    cluster             = optional(string)
    nodes_rg            = optional(string)
    registry            = optional(string)
    resource_group      = optional(string)
    gateway             = optional(string)
    network             = optional(string)
    cluster_identity    = optional(string)
    controller_identity = optional(string)
    subnets             = optional(map(string), {})
  })
  default = {}
}

variable "tags" {
  type    = map(string)
  default = {}
}

variable "node_count" {
  type    = number
  default = 2
}

variable "vm_size" {
  type    = string
  default = "Standard_D2s_v5"
}

variable "vnet_cidr" {
  type    = string
  default = "10.41.0.0/16"
}

variable "node_subnet_cidr" {
  type    = string
  default = "10.41.0.0/22"
}

variable "registry" {
  description = "Create a Basic registry, opt into Premium Private Link or connect an existing registry by resource ID. The endpoint subnet is only created for private access."
  type = object({
    existing_id          = optional(string)
    private_access       = optional(bool, false)
    endpoint_subnet_cidr = optional(string, "10.41.6.0/27")
  })
  default  = {}
  nullable = false

  validation {
    condition = !var.registry.private_access || (
      can(cidrnetmask(var.registry.endpoint_subnet_cidr)) &&
      try(tonumber(split("/", var.registry.endpoint_subnet_cidr)[1]) <= 29, false)
    )
    error_message = "Use an IPv4 subnet of /29 or larger for the registry private endpoint."
  }
}

variable "service_cidr" {
  type    = string
  default = "10.42.0.0/16"
}

variable "dns_service_ip" {
  type    = string
  default = "10.42.0.10"
}

variable "gateway_subnets" {
  type    = map(string)
  default = { byo = "10.41.4.0/24", managed = "10.41.5.0/24" }
}

variable "gateway_modes" {
  type    = set(string)
  default = []
  validation {
    condition     = length(setsubtract(var.gateway_modes, ["byo", "managed"])) == 0
    error_message = "Valid modes are byo and managed."
  }
}
