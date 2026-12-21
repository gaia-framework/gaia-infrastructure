mock_provider "azurerm" {}
mock_provider "azapi" {}
variables {
  subscription_id   = "11111111-1111-1111-1111-111111111111"
  suffix            = "example1234"
  operator_ip       = "192.0.2.10"
  db_admin_password = "unit-test-placeholder-only"
  api_settings      = {}
  api_image         = "apps/api:example"
  web_image         = "apps/web:example"
}
run "bootstrap" {
  command = plan
  assert {
    condition     = length(azurerm_virtual_network.registry) == 0 && azurerm_role_assignment.pull.role_definition_name == "AcrPull"
    error_message = "Default deployments must keep credential-free managed identity pulls without additional networking."
  }
  assert {
    condition     = length(module.app) == 0 && length(azurerm_service_plan.apps) == 1
    error_message = "Bootstrap should prepare one shared plan before images are published."
  }
}

run "authenticated_basic_registry" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    name                = "exampleimages"
    resource_group_name = "example-services"
    location            = "eastus2"
    sku                 = "Basic"
  }
  assert {
    condition = (
      length(azurerm_container_registry.this[*]) == 1 &&
      alltrue([for registry in azurerm_container_registry.this[*] :
        registry.sku == "Basic" && !registry.admin_enabled &&
        registry.anonymous_pull_enabled != true && registry.public_network_access_enabled != false
      ])
    )
    error_message = "The shared Basic registry must remain reachable and require authenticated pulls without an admin account."
  }
}

run "external_plan" {
  command = plan
  variables {
    enable_apps      = true
    existing_plan_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Web/serverFarms/existing"
  }
  assert {
    condition     = length(module.app) == 2 && length(azurerm_service_plan.apps) == 0
    error_message = "Both sites should consume the existing plan without creating another."
  }
  assert {
    condition     = alltrue([for app in module.app : app.enabled && !app.vnet_image_pull_enabled && app.virtual_network_subnet_id == null])
    error_message = "Reusing a plan alone must not change either site's network or image routing."
  }
}

run "private_network_and_secrets_identity_are_api_only" {
  command = plan
  variables {
    enable_apps                   = true
    api_key_vault_identity_id     = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.ManagedIdentity/userAssignedIdentities/workflow-secrets"
    api_virtual_network_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/workflows/subnets/api"
  }
  assert {
    condition = (
      module.app["api"].key_vault_reference_identity_id == var.api_key_vault_identity_id &&
      module.app["api"].virtual_network_subnet_id == var.api_virtual_network_subnet_id &&
      module.app["web"].key_vault_reference_identity_id == null &&
      module.app["web"].virtual_network_subnet_id == null
    )
    error_message = "Only the API site should use the workflow secrets identity and delegated subnet."
  }
}
