variable "containerapp_name" { type = string }
variable "environment_name" { type = string }
variable "location" { type = string }
variable "resource_group_name" { type = string }
variable "acr_login_server" {
  type    = string
  default = null
}
variable "container_name" { type = string }
variable "image" { type = string }
variable "cpu" { default = 0.5 }
variable "memory" { default = "1.0Gi" }
variable "env_vars" {
  type    = map(string)
  default = {}
}
variable "min_replicas" { default = 1 }
variable "max_replicas" { default = 1 }
variable "revision_mode" { default = "Single" }
variable "ingress_external_enabled" {
  type     = bool
  default  = false
  nullable = false
}
variable "enable_ingress" {
  type    = bool
  default = true
}
variable "ingress_target_port" { default = 80 }
variable "ingress_transport" { default = "auto" }
variable "client_certificate_mode" {
  type        = string
  default     = null
  description = "Internal HTTP ingress defaults to require. External HTTP ingress uses the Azure default (ignore). Omit for TCP or disabled ingress."

  validation {
    condition     = var.client_certificate_mode == null ? true : contains(["ignore", "accept", "require"], var.client_certificate_mode)
    error_message = "client_certificate_mode must be ignore, accept or require."
  }
}

variable "containerapp_identity_resource_id" {
  type = string
}

variable "existing_environment_id" {
  type    = string
  default = null
}
variable "tags" {
  type    = map(string)
  default = {}
}

variable "key_vault_secrets" {
  type        = map(object({ env = string, uri = string }))
  default     = {}
  description = "Container secret names mapped to environment variables and Azure Key Vault secret URIs."
}
