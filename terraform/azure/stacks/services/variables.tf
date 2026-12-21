variable "subscription_id" { type = string }

variable "resource_group_name" { type = string }

variable "location" { type = string }

variable "tags" {
  type    = map(string)
  default = {}
}

variable "vault" {
  type    = object({ name = string, allowed_ips = optional(set(string), []), purge_protection = optional(bool, true) })
  default = null
}

variable "mqtt" {
  type = object({
    name                 = string
    gateway_identity     = string
    provisioner_identity = string
    diagnostics = optional(object({
      existing_workspace_id = optional(string)
      workspace = optional(object({
        name              = string
        retention_in_days = optional(number, 30)
      }))
    }))
  })
  default = null

  validation {
    condition = try(var.mqtt.diagnostics, null) == null ? true : (
      (var.mqtt.diagnostics.existing_workspace_id != null) != (var.mqtt.diagnostics.workspace != null)
    )
    error_message = "For MQTT diagnostics, specify exactly one of existing_workspace_id or workspace."
  }

  validation {
    condition = try(var.mqtt.diagnostics.existing_workspace_id, null) == null ? true : can(regex(
      "(?i)^/subscriptions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/resourcegroups/[^/]+/providers/microsoft\\.operationalinsights/workspaces/[^/]+$",
      var.mqtt.diagnostics.existing_workspace_id
    ))
    error_message = "existing_workspace_id must be the full Azure resource ID of a Log Analytics workspace."
  }
}

variable "container_app" {
  type = object({
    name                    = string
    environment             = string
    existing_environment_id = optional(string)
    identity                = string
    image                   = string
    registry                = optional(object({ hostname = string, id = string }))
    target_port             = optional(number, 80)
    external                = optional(bool, false)
    enable_ingress          = optional(bool, true)
    client_certificate_mode = optional(string)
    env                     = optional(map(string), {})
    key_vault_secrets       = optional(map(object({ env = string, uri = string })), {})
    secret_read_scopes      = optional(set(string), [])
  })
  default = null
}

variable "waf" {
  type    = object({ name = string, gateway = optional(object({ name = string, id = string })) })
  default = null
}
