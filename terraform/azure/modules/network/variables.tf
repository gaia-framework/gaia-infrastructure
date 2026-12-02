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
variable "address_space" {
  type = list(string)
}
variable "subnets" {
  type = map(object({
    name                            = optional(string)
    prefixes                        = list(string)
    gateway_delegation              = optional(bool, false)
    default_outbound_access_enabled = optional(bool)
  }))
}
