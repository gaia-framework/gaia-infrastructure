variable "name" {
  description = "The name of the ACR."
  type        = string
}

variable "resource_group_name" {
  description = "Resource group name."
  type        = string
}

variable "location" {
  description = "Azure region."
  type        = string
}

variable "sku" {
  description = "ACR SKU (Basic, Standard, Premium)."
  type        = string
  default     = "Standard"
}

variable "tags" {
  description = "Tags for the ACR."
  type        = map(string)
  default     = {}
}
