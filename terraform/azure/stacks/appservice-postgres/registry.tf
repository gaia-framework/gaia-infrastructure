variable "registry" {
  description = "Use an existing registry ID or provision ACR. Private access integrates both sites with the same VNet."
  type = object({
    existing_id        = optional(string)
    private_access     = optional(bool, false)
    vnet_cidr          = optional(string, "10.43.0.0/24")
    endpoint_subnet_id = optional(string)
  })
  default  = {}
  nullable = false

  validation {
    condition     = can(cidrnetmask(var.registry.vnet_cidr)) && try(tonumber(split("/", var.registry.vnet_cidr)[1]) <= 24, false)
    error_message = "Use an IPv4 network of /24 or larger for the registry VNet."
  }

  validation {
    condition     = var.registry.endpoint_subnet_id == null || var.registry.private_access
    error_message = "An endpoint subnet requires private_access = true."
  }
}

locals {
  subnet_pattern        = "^(/subscriptions/[^/]+/resourceGroups/[^/]+/providers/Microsoft[.]Network/virtualNetworks/[^/]+)/subnets/[^/]+$"
  endpoint_vnet         = try(regex(local.subnet_pattern, var.registry.endpoint_subnet_id)[0], null)
  integration_vnet      = try(regex(local.subnet_pattern, var.api_virtual_network_subnet_id)[0], null)
  app_region            = coalesce(var.app_service_region, var.region)
  create_registry_vnet  = var.registry.private_access && var.registry.endpoint_subnet_id == null
  integration_subnet_id = local.create_registry_vnet ? azurerm_subnet.integration[0].id : var.api_virtual_network_subnet_id
  registry_endpoint = var.registry.private_access ? {
    location           = local.app_region
    subnet_id          = local.create_registry_vnet ? azurerm_subnet.endpoint[0].id : var.registry.endpoint_subnet_id
    virtual_network_id = local.create_registry_vnet ? azurerm_virtual_network.registry[0].id : local.endpoint_vnet
  } : null
}

resource "azurerm_virtual_network" "registry" {
  count               = local.create_registry_vnet ? 1 : 0
  name                = "app-${var.suffix}"
  resource_group_name = azurerm_resource_group.test.name
  location            = local.app_region
  address_space       = [var.registry.vnet_cidr]
  tags                = var.tags
}

resource "azurerm_subnet" "integration" {
  count                = local.create_registry_vnet ? 1 : 0
  name                 = "integration"
  resource_group_name  = azurerm_resource_group.test.name
  virtual_network_name = azurerm_virtual_network.registry[0].name
  address_prefixes     = [cidrsubnet(var.registry.vnet_cidr, 2, 0)]

  delegation {
    name = "apps"
    service_delegation {
      name    = "Microsoft.Web/serverFarms"
      actions = ["Microsoft.Network/virtualNetworks/subnets/action"]
    }
  }
}

resource "azurerm_subnet" "endpoint" {
  count                = local.create_registry_vnet ? 1 : 0
  name                 = "registry"
  resource_group_name  = azurerm_resource_group.test.name
  virtual_network_name = azurerm_virtual_network.registry[0].name
  address_prefixes     = [cidrsubnet(var.registry.vnet_cidr, 2, 1)]
}
