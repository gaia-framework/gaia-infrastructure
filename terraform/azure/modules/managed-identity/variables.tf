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
variable "federations" {
  type    = map(object({ issuer = string, subject = string }))
  default = {}
}
