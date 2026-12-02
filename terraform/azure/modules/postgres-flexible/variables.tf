variable "name" {
  type = string
}
variable "resource_group_name" {
  type = string
}
variable "location" {
  type = string
}
variable "administrator_login" {
  type = string
}
variable "database_name" {
  type = string
}
variable "sku" {
  type    = string
  default = "B_Standard_B1ms"
}
variable "server_version" {
  type    = string
  default = "17"
}
variable "storage_mb" {
  type    = number
  default = 32768
}
variable "backup_retention_days" {
  type    = number
  default = 7
}
variable "zone" {
  type    = string
  default = null
}
variable "tags" {
  type    = map(string)
  default = {}
}
variable "firewall_ips" {
  type    = set(string)
  default = []
  validation {
    condition     = alltrue([for ip in var.firewall_ips : can(cidrnetmask("${ip}/32")) && ip != "0.0.0.0"])
    error_message = "Supply individual IPv4 clients. Azure reserves 0.0.0.0 for broad access from Azure services."
  }
}
variable "administrator_password" {
  type      = string
  sensitive = true
}
