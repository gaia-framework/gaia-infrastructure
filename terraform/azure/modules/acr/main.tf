# The Basic stacks use the public endpoint with managed identities. See
# terraform/azure/README.md for the network requirements of private registries.
resource "azurerm_container_registry" "this" {
  name                = var.name
  resource_group_name = var.resource_group_name
  location            = var.location
  sku                 = var.sku
  admin_enabled       = false
  tags                = var.tags
}
