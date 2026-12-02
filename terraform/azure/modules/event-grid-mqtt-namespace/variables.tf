variable "name" {
  type = string
}

variable "resource_group_name" {
  type = string
}

variable "location" {
  type = string
}

variable "topic_root" {
  type    = string
  default = "gaia/v1"
}

variable "maximum_client_sessions_per_authentication_name" {
  type        = number
  default     = 4
  description = "Maximum concurrent MQTT sessions for one authentication name. Four supports two gateway replicas with one old/new token-refresh overlap each."

  validation {
    condition     = var.maximum_client_sessions_per_authentication_name >= 2 && var.maximum_client_sessions_per_authentication_name <= 100
    error_message = "maximum_client_sessions_per_authentication_name must be between 2 and 100."
  }
}

variable "gateway_identity_name" {
  type = string
}

variable "provisioner_identity_name" {
  type = string
}

variable "log_analytics_workspace_id" {
  type     = string
  default  = null
  nullable = true
}

variable "enable_diagnostics" {
  type        = bool
  default     = false
  description = "Create the namespace diagnostic setting. Set this explicitly so fresh plans do not depend on an unknown workspace ID."
}

variable "developer_principal_id" {
  type     = string
  default  = null
  nullable = true
}

variable "alert_action_group_ids" {
  type        = list(string)
  default     = []
  description = "Optional Azure Monitor action groups notified by MQTT namespace alerts."
}

variable "capacity_pressure_bytes_per_five_minutes" {
  type        = number
  default     = 251658240
  description = "Five-minute MQTT byte threshold representing 80 percent of one throughput unit."
}

variable "tags" {
  type    = map(string)
  default = {}
}
