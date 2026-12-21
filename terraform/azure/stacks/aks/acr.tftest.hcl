mock_provider "azurerm" {
  mock_data "azurerm_client_config" {
    defaults = { subscription_id = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa" }
  }
}
mock_provider "azapi" {}

variables {
  name                = "exampleimages"
  location            = "eastus2"
  resource_group_name = "example-stack"
  sku                 = "Basic"
}

run "basic" {
  command = plan
  module { source = "../../modules/acr" }
  assert {
    condition = (
      azurerm_container_registry.this[0].sku == "Basic" &&
      azurerm_container_registry.this[0].public_network_access_enabled &&
      !azurerm_container_registry.this[0].admin_enabled &&
      azurerm_container_registry.this[0].anonymous_pull_enabled != true &&
      length(azurerm_private_endpoint.registry) == 0 &&
      length(azurerm_private_dns_zone.registry) == 0 &&
      output.pull_role_name == "AcrPull"
    )
    error_message = "The default deployment must retain authenticated Basic access without private networking."
  }
}

run "managed_private" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    sku = "Premium"
    private_endpoint = {
      virtual_network_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-stack/providers/Microsoft.Network/virtualNetworks/cluster"
      subnet_id          = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-stack/providers/Microsoft.Network/virtualNetworks/cluster/subnets/registry"
    }
  }
  assert {
    condition = (
      !azurerm_container_registry.this[0].public_network_access_enabled &&
      azurerm_container_registry.this[0].data_endpoint_enabled &&
      !azurerm_container_registry.this[0].admin_enabled &&
      azurerm_private_endpoint.registry[0].subnet_id == var.private_endpoint.subnet_id &&
      azurerm_private_endpoint.registry[0].private_service_connection[0].subresource_names[0] == "registry" &&
      length(azurerm_private_endpoint.registry[0].private_dns_zone_group) == 1 &&
      azurerm_private_dns_zone.registry[0].name == "privatelink.azurecr.io" &&
      azurerm_private_dns_zone_virtual_network_link.registry[0].virtual_network_id == var.private_endpoint.virtual_network_id
    )
    error_message = "The registry and data endpoints need a private connection, DNS registration and a link to the workload VNet."
  }
}

run "existing_public" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/external/providers/Microsoft.ContainerRegistry/registries/sharedimages"
  }
  override_data {
    target = data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedimages-abc123.azurecr.io", publicNetworkAccess = "Enabled", roleAssignmentMode = "LegacyRegistryPermissions" } } }
  }
  assert {
    condition = (
      length(azurerm_container_registry.this) == 0 &&
      length(azurerm_private_endpoint.registry) == 0 &&
      output.id == var.existing_id && output.login_server == "sharedimages-abc123.azurecr.io" &&
      output.pull_role_name == "AcrPull"
    )
    error_message = "Use the existing registry's actual login server, including a domain name label hash."
  }
}

run "reject_registry_in_workload_group" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    existing_id = "/subscriptions/AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA/resourceGroups/EXAMPLE-STACK/providers/Microsoft.ContainerRegistry/registries/sharedimages"
  }
  override_data {
    target = data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedimages-abc123.azurecr.io", publicNetworkAccess = "Enabled", roleAssignmentMode = "LegacyRegistryPermissions" } } }
  }
  expect_failures = [output.id]
}

run "same_group_name_in_another_subscription" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    existing_id = "/subscriptions/22222222-2222-2222-2222-222222222222/resourceGroups/EXAMPLE-STACK/providers/Microsoft.ContainerRegistry/registries/sharedimages"
  }
  override_data {
    target = data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedimages.azurecr.io", publicNetworkAccess = "Enabled", roleAssignmentMode = "LegacyRegistryPermissions" } } }
  }
  assert {
    condition     = output.id == var.existing_id && length(azurerm_container_registry.this) == 0
    error_message = "Only the workload subscription's group is owned by this stack."
  }
}

run "reject_missing_private_network" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/external/providers/Microsoft.ContainerRegistry/registries/sharedimages"
  }
  override_data {
    target = data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedimages.azurecr.io", publicNetworkAccess = "Disabled", roleAssignmentMode = "AbacRepositoryPermissions" } } }
  }
  expect_failures = [output.id]
}

run "reject_malformed_id" {
  command = plan
  module { source = "../../modules/acr" }
  variables { existing_id = "sharedimages.azurecr.io" }
  expect_failures = [var.existing_id]
}

run "existing_private_abac" {
  command = plan
  module { source = "../../modules/acr" }
  variables {
    existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/external/providers/Microsoft.ContainerRegistry/registries/privateimages"
    private_endpoint = {
      virtual_network_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-stack/providers/Microsoft.Network/virtualNetworks/cluster"
      subnet_id          = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-stack/providers/Microsoft.Network/virtualNetworks/cluster/subnets/registry"
    }
  }
  override_data {
    target = data.azapi_resource.existing
    values = {
      output = {
        sku = { name = "Premium" }
        properties = {
          loginServer         = "privateimages.azurecr.io"
          publicNetworkAccess = "Disabled"
          roleAssignmentMode  = "AbacRepositoryPermissions"
        }
      }
    }
  }
  assert {
    condition = (
      length(azurerm_container_registry.this) == 0 &&
      azurerm_private_endpoint.registry[0].private_service_connection[0].private_connection_resource_id == var.existing_id &&
      output.pull_role_name == "Container Registry Repository Reader"
    )
    error_message = "Keep ownership separate and grant the ABAC reader role for an existing private registry."
  }
}
