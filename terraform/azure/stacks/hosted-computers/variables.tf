variable "subscription_id" {
  type = string
}

variable "resource_group_name" {
  type        = string
  description = "New dedicated group for this installation's guest infrastructure and GAIA-managed Computers."
}

variable "location" {
  type = string
}

variable "gallery_name" {
  type        = string
  description = "Azure Compute Gallery for the installation-specific signed guest. Publish image versions separately."
}

variable "vnet_cidr" {
  type        = string
  description = "IPv4 range for the dedicated guest VNet; choose a range routable to this installation."
}

variable "guest_subnet_cidr" {
  type = string
}

variable "allocator" {
  description = "Create an AKS federated identity, or assign the role to an existing dedicated service principal."
  type = object({
    existing_principal_id = optional(string)
    federation = optional(object({
      issuer_url      = string
      namespace       = string
      service_account = string
    }))
  })

  validation {
    condition = (
      (var.allocator.existing_principal_id == null) != (var.allocator.federation == null)
      && (var.allocator.existing_principal_id == null || can(regex("^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$", var.allocator.existing_principal_id)))
      && (var.allocator.federation == null || try(
        can(regex("^https://[^?# ]+/$", var.allocator.federation.issuer_url))
        && alltrue([for name in [var.allocator.federation.namespace, var.allocator.federation.service_account] :
      can(regex("^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$", name))]), false))
    )
    error_message = "Choose exactly one dedicated principal ID or AKS issuer URL and exact Kubernetes namespace and service-account names."
  }
}

variable "tags" {
  type    = map(string)
  default = {}
}
