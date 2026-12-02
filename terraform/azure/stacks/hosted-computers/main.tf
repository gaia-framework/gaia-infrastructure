resource "azurerm_resource_group" "guests" {
  name     = var.resource_group_name
  location = var.location
  tags     = var.tags
}

module "network" {
  source              = "../../modules/network"
  name                = "computer-network"
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  address_space       = [var.vnet_cidr]
  subnets = {
    guests = { prefixes = [var.guest_subnet_cidr], default_outbound_access_enabled = false }
  }
  tags = var.tags
}

resource "azurerm_public_ip" "egress" {
  name                = "computer-egress"
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  sku                 = "Standard"
  allocation_method   = "Static"
  tags                = var.tags
}

resource "azurerm_nat_gateway" "guests" {
  name                = "computer-egress"
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  sku_name            = "Standard"
  tags                = var.tags
}

resource "azurerm_nat_gateway_public_ip_association" "egress" {
  nat_gateway_id       = azurerm_nat_gateway.guests.id
  public_ip_address_id = azurerm_public_ip.egress.id
}

resource "azurerm_subnet_nat_gateway_association" "egress" {
  subnet_id      = module.network.subnet_ids["guests"]
  nat_gateway_id = azurerm_nat_gateway.guests.id
}

resource "azurerm_network_security_group" "guests" {
  name                = "computer-guests"
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  tags                = var.tags

  # Agents initiate the connection to GAIA. Deny unsolicited inbound even from peered VNets.
  security_rule {
    name                       = "DenyUnsolicitedInbound"
    priority                   = 4000
    direction                  = "Inbound"
    access                     = "Deny"
    protocol                   = "*"
    source_port_range          = "*"
    destination_port_range     = "*"
    source_address_prefix      = "*"
    destination_address_prefix = "*"
  }
}

resource "azurerm_subnet_network_security_group_association" "guests" {
  subnet_id                 = module.network.subnet_ids["guests"]
  network_security_group_id = azurerm_network_security_group.guests.id
}

resource "azurerm_shared_image_gallery" "guests" {
  name                = var.gallery_name
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  tags                = var.tags
}
