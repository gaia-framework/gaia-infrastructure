resource "azurerm_key_vault" "this" {
  name                          = var.name
  resource_group_name           = var.resource_group_name
  location                      = var.location
  tenant_id                     = var.tenant_id
  sku_name                      = "standard"
  rbac_authorization_enabled    = true
  purge_protection_enabled      = var.purge_protection_enabled
  public_network_access_enabled = length(var.allowed_ips) > 0
  network_acls {
    bypass         = "None"
    default_action = "Deny"
    ip_rules       = var.allowed_ips
  }
  tags = var.tags
}
