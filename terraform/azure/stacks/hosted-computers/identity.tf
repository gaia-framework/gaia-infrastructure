module "allocator" {
  source              = "../../modules/managed-identity"
  count               = var.allocator.federation == null ? 0 : 1
  name                = "computer-allocator"
  resource_group_name = azurerm_resource_group.guests.name
  location            = var.location
  federations = {
    maintenance = {
      issuer  = var.allocator.federation.issuer_url
      subject = "system:serviceaccount:${var.allocator.federation.namespace}:${var.allocator.federation.service_account}"
    }
  }
  tags = var.tags
}

# Mirrors the Framework's hosted-allocator-role.bicep contract.
resource "azurerm_role_definition" "allocator" {
  name              = "GAIA hosted Computers allocator ${substr(sha256(lower(azurerm_resource_group.guests.id)), 0, 16)}"
  scope             = azurerm_resource_group.guests.id
  assignable_scopes = [azurerm_resource_group.guests.id]
  description       = "Provision and power private Computers for this installation. Retirement belongs to a separate operator."
  permissions {
    actions = [
      "Microsoft.Compute/disks/read",
      "Microsoft.Compute/disks/write",
      "Microsoft.Compute/virtualMachines/read",
      "Microsoft.Compute/virtualMachines/write",
      "Microsoft.Compute/virtualMachines/instanceView/read",
      "Microsoft.Compute/virtualMachines/start/action",
      "Microsoft.Compute/virtualMachines/deallocate/action",
      "Microsoft.Compute/galleries/read",
      "Microsoft.Compute/galleries/images/read",
      "Microsoft.Compute/galleries/images/versions/read",
      "Microsoft.Network/networkInterfaces/read",
      "Microsoft.Network/networkInterfaces/write",
      "Microsoft.Network/networkInterfaces/join/action",
      "Microsoft.Network/virtualNetworks/subnets/join/action",
      "Microsoft.Network/networkSecurityGroups/join/action",
    ]
  }
}

resource "azurerm_role_assignment" "allocator" {
  scope              = azurerm_resource_group.guests.id
  role_definition_id = azurerm_role_definition.allocator.role_definition_resource_id
  principal_id       = var.allocator.federation == null ? var.allocator.existing_principal_id : module.allocator[0].principal_id
  principal_type     = "ServicePrincipal"
}
