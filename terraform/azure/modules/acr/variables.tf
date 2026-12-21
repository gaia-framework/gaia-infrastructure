variable "name" {
  description = "The name of the ACR."
  type        = string
}

variable "resource_group_name" {
  description = "Resource group name."
  type        = string
}

variable "location" {
  description = "Azure region."
  type        = string
}

variable "sku" {
  description = "ACR SKU (Basic, Standard, Premium)."
  type        = string
  default     = "Standard"
}

variable "tags" {
  description = "Tags for the ACR."
  type        = map(string)
  default     = {}
}

variable "existing_id" {
  type        = string
  default     = null
  description = "Resource ID of an operator-owned ACR outside the stack resource group."
  validation {
    condition     = var.existing_id == null || can(regex("(?i)^/subscriptions/[a-f0-9-]{36}/resourceGroups/[^/]+/providers/Microsoft[.]ContainerRegistry/registries/[a-z0-9]{5,50}$", var.existing_id))
    error_message = "Supply the full Azure resource ID of an existing container registry."
  }
}

variable "private_endpoint" {
  description = "Create a private connection and DNS zone in the consumer network. The VNet must not already have a privatelink.azurecr.io zone link."
  type = object({
    virtual_network_id = string
    subnet_id          = string
    location           = optional(string)
  })
  default = null
}
