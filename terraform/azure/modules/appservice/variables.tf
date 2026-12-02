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
