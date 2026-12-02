resource "azurerm_virtual_network" "this" {
  name                = var.name
  address_space       = var.address_space
  location            = var.location
  resource_group_name = var.resource_group_name
  tags                = var.tags
}
resource "azurerm_subnet" "this" {
  for_each                        = var.subnets
  name                            = coalesce(each.value.name, each.key)
  resource_group_name             = var.resource_group_name
  virtual_network_name            = azurerm_virtual_network.this.name
  address_prefixes                = each.value.prefixes
  default_outbound_access_enabled = each.value.default_outbound_access_enabled
  dynamic "delegation" {
    for_each = each.value.gateway_delegation ? [1] : []
    content {
      name = "agc"
      service_delegation {
        name    = "Microsoft.ServiceNetworking/trafficControllers"
        actions = ["Microsoft.Network/virtualNetworks/subnets/join/action"]
      }
    }
  }
}
