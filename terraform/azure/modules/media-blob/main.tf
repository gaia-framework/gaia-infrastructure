terraform {
  required_providers {
    azapi = { source = "Azure/azapi", version = "~> 2.4" }
  }
}

variable "storage" {
  type = object({
    account_name        = optional(string)
    existing_account_id = optional(string)
    container_name      = string
    allowed_ips         = optional(set(string), [])
    allowed_subnet_ids  = optional(set(string), [])
  })
  validation {
    condition = (
      (var.storage.account_name == null) != (var.storage.existing_account_id == null) &&
      (var.storage.account_name == null || can(regex("^[a-z0-9]{3,24}$", var.storage.account_name))) &&
      (var.storage.existing_account_id == null || can(regex("(?i)^/subscriptions/[0-9a-f-]{36}/resourceGroups/[^/]+/providers/Microsoft[.]Storage/storageAccounts/[a-z0-9]{3,24}$", var.storage.existing_account_id))) &&
      can(regex("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$", var.storage.container_name)) &&
      !strcontains(var.storage.container_name, "--")
    )
    error_message = "Supply one new account name or existing account resource ID, and a valid private container name."
  }
  validation {
    condition     = var.storage.existing_account_id == null || length(var.storage.allowed_ips) + length(var.storage.allowed_subnet_ids) == 0
    error_message = "Configure the firewall on an existing account with its owner."
  }
}
variable "resource_group_id" { type = string }
variable "location" { type = string }
variable "tags" { type = map(string) }

resource "azapi_resource" "account" {
  count     = var.storage.existing_account_id == null ? 1 : 0
  type      = "Microsoft.Storage/storageAccounts@2023-05-01"
  name      = var.storage.account_name
  parent_id = var.resource_group_id
  location  = var.location
  tags      = var.tags
  body = {
    kind = "StorageV2"
    sku  = { name = "Standard_LRS" }
    properties = {
      allowBlobPublicAccess    = false
      allowSharedKeyAccess     = true
      minimumTlsVersion        = "TLS1_2"
      supportsHttpsTrafficOnly = true
      networkAcls = {
        defaultAction       = "Deny"
        bypass              = "None"
        ipRules             = [for ip in var.storage.allowed_ips : { value = ip, action = "Allow" }]
        virtualNetworkRules = [for subnet in var.storage.allowed_subnet_ids : { id = subnet, action = "Allow" }]
      }
    }
  }
}

locals {
  account_id = var.storage.existing_account_id != null ? var.storage.existing_account_id : azapi_resource.account[0].id
}

resource "azapi_resource" "container" {
  type      = "Microsoft.Storage/storageAccounts/blobServices/containers@2023-05-01"
  parent_id = "${local.account_id}/blobServices/default"
  name      = var.storage.container_name
  body      = { properties = { publicAccess = "None" } }
}

output "destination" {
  depends_on = [azapi_resource.container]
  value = {
    account_name   = var.storage.existing_account_id == null ? var.storage.account_name : basename(var.storage.existing_account_id)
    container_name = var.storage.container_name
  }
}
