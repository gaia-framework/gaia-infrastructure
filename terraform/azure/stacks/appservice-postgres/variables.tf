variable "subscription_id" { type = string }

variable "suffix" {
  type = string
  validation {
    condition     = can(regex("^[a-z0-9]{8,14}$", var.suffix))
    error_message = "Use a unique lowercase alphanumeric suffix, 8 to 14 characters."
  }
}

variable "region" {
  type    = string
  default = "centralus"
}

variable "operator_ip" { type = string }

variable "app_service_region" {
  type        = string
  default     = null
  description = "Optional separate region when the database region has insufficient App Service quota."
}

variable "db_admin_password" {
  type      = string
  sensitive = true
}

variable "api_key_vault_identity_id" {
  description = "Existing user-assigned identity used by the API site to resolve Key Vault app setting references."
  type        = string
  default     = null
}

variable "api_virtual_network_subnet_id" {
  description = "Existing same-region subnet delegated to Microsoft.Web/serverFarms for private outbound connections from the API."
  type        = string
  default     = null
}

variable "api_settings" {
  type      = map(string)
  sensitive = true
}

variable "api_image" { type = string }

variable "web_image" { type = string }

variable "precreate_apps" {
  description = "Provision both sites disabled while enable_apps is false, so networking and database firewall rules can be prepared before first startup."
  type        = bool
  default     = false
  nullable    = false
}

variable "enable_apps" {
  description = "Start both sites. When false, sites exist only if precreate_apps is true."
  type        = bool
  default     = false
  nullable    = false
}

variable "app_egress_ips" {
  type    = set(string)
  default = []
}

variable "names" {
  type    = object({ api = optional(string), web = optional(string), registry = optional(string), postgres = optional(string), plan = optional(string), resource_group = optional(string) })
  default = {}
}

variable "plan_sku" {
  type    = string
  default = "B2"
}

variable "existing_plan_id" {
  type    = string
  default = null
}

variable "postgres_zone" {
  type    = string
  default = null
}

variable "postgres_sku" {
  type    = string
  default = "B_Standard_B1ms"
}

variable "postgres_version" {
  type    = string
  default = "17"
}

variable "postgres_storage_mb" {
  type    = number
  default = 32768
}

variable "postgres_backup_retention_days" {
  type    = number
  default = 7
}

variable "database_name" {
  type    = string
  default = "gaia"
}

variable "administrator_login" {
  type    = string
  default = "gaia_bootstrap"
}

variable "tags" {
  type    = map(string)
  default = {}
}

variable "api_startup_command" {
  type    = string
  default = null
}

variable "config_mount" {
  type    = object({ name = string, type = string, account_name = string, share_name = string, mount_path = string })
  default = null
}

variable "mount_access_key" {
  type      = string
  sensitive = true
  default   = null
}

variable "runtime_login" {
  type    = string
  default = "gaia"
}

variable "site_allowed_cidrs" {
  type        = list(string)
  default     = null
  description = "Permitted clients for both sites and SCM. Defaults to the operator IPv4 address."
}

variable "web_settings" {
  description = "Runtime variables specific to the selected frontend image."
  type        = map(string)
  default     = {}
}
