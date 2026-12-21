# The Basic stacks use the public endpoint with managed identities. See
# terraform/azure/README.md for the network requirements of private registries.
resource "azurerm_container_registry" "this" {
  count                         = local.existing ? 0 : 1
  name                          = var.name
  resource_group_name           = var.resource_group_name
  location                      = var.location
  sku                           = var.sku
  admin_enabled                 = false
  public_network_access_enabled = !local.private
  data_endpoint_enabled         = local.private
  tags                          = var.tags

  lifecycle {
    precondition {
      condition     = !local.private || var.sku == "Premium"
      error_message = "Private Link requires a Premium registry."
    }
  }
}
