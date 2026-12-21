variable "name" {
  type = string
}
variable "resource_group_name" {
  type = string
}
variable "location" {
  type = string
}
variable "service_plan_id" {
  type = string
}
variable "registry_hostname" {
  type = string
}
variable "image" {
  type = string
}
variable "health_check_path" {
  type = string
}
variable "allowed_cidrs" {
  type = list(string)
}
variable "key_vault_reference_identity_id" {
  description = "Existing user-assigned identity to attach for Key Vault app setting references."
  type        = string
  default     = null
}

variable "virtual_network_subnet_id" {
  description = "Existing same-region subnet delegated to Microsoft.Web/serverFarms for outbound connections."
  type        = string
  default     = null
}

variable "vnet_image_pull_enabled" {
  description = "Route container image pulls through the app's integrated subnet."
  type        = bool
  default     = false
  nullable    = false
}

variable "enabled" {
  description = "Allow the site to start. A disabled site retains its name, network integration and outbound IPs."
  type        = bool
  default     = true
  nullable    = false
}

variable "pull_identity" {
  type = object({ id = string, client_id = string })
}
variable "tags" {
  type    = map(string)
  default = {}
}
variable "websockets_enabled" {
  type    = bool
  default = true
}
variable "startup_command" {
  type    = string
  default = null
}
variable "config_mount" {
  type    = object({ name = string, type = string, account_name = string, share_name = string, mount_path = string })
  default = null
}
variable "settings" {
  type      = map(string)
  sensitive = true
  default   = {}
}
variable "mount_access_key" {
  type      = string
  sensitive = true
  default   = null
}
