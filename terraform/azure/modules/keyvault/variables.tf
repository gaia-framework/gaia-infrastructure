variable "name" {
  type = string
}
variable "resource_group_name" {
  type = string
}
variable "location" {
  type = string
}
variable "tags" {
  type    = map(string)
  default = {}
}
variable "tenant_id" {
  type = string
}
variable "purge_protection_enabled" {
  type    = bool
  default = true
}
variable "allowed_ips" {
  type    = set(string)
  default = []
}
