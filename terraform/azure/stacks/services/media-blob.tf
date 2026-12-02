variable "media_blob" {
  description = "Optional new private recording container in a new or existing storage account."
  type = object({
    account_name        = optional(string)
    existing_account_id = optional(string)
    container_name      = string
    allowed_ips         = optional(set(string), [])
    allowed_subnet_ids  = optional(set(string), [])
  })
  default = null
}

module "media_blob" {
  count             = var.media_blob == null ? 0 : 1
  source            = "../../modules/media-blob"
  storage           = var.media_blob
  resource_group_id = azurerm_resource_group.services.id
  location          = var.location
  tags              = var.tags
}

output "media_blob" {
  value = var.media_blob == null ? null : module.media_blob[0].destination
}
