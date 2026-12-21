locals {
  private  = var.private_endpoint != null
  existing = var.existing_id != null
  pull_roles = {
    LegacyRegistryPermissions = "AcrPull"
    AbacRepositoryPermissions = "Container Registry Repository Reader"
  }
  metadata    = local.existing ? data.azapi_resource.existing[0].output : null
  registry_id = local.existing ? data.azapi_resource.existing[0].resource_id : azurerm_container_registry.this[0].id
}

# The consumer's subscription can differ from the registry owner's subscription.
data "azurerm_client_config" "consumer" {
  count = local.existing ? 1 : 0
}

# Read management-plane metadata only. Do not list the owner's admin credentials.
data "azapi_resource" "existing" {
  count       = local.existing ? 1 : 0
  type        = "Microsoft.ContainerRegistry/registries@2025-11-01"
  resource_id = var.existing_id
  response_export_values = [
    "properties.loginServer", "properties.roleAssignmentMode",
    "properties.publicNetworkAccess", "sku.name"
  ]

  lifecycle {
    postcondition {
      condition     = try(contains(keys(local.pull_roles), self.output.properties.roleAssignmentMode), false)
      error_message = "The existing registry must report a supported RBAC or ABAC role assignment mode."
    }
  }
}

moved {
  from = azurerm_container_registry.this
  to   = azurerm_container_registry.this[0]
}
