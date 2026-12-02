resource "azurerm_application_load_balancer" "agc" {
  name                = var.agc_name
  location            = var.location
  resource_group_name = var.resource_group_name
  tags                = var.tags
}

resource "azurerm_application_load_balancer_subnet_association" "agc" {
  name                         = "${var.agc_name}-association"
  application_load_balancer_id = azurerm_application_load_balancer.agc.id
  subnet_id                    = var.agc_subnet_id
  tags                         = var.tags
}

resource "azurerm_application_load_balancer_frontend" "frontend" {
  name                         = "${var.agc_name}-frontend"
  application_load_balancer_id = azurerm_application_load_balancer.agc.id
}
