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
  enable_apps       = true
}

run "precreate_private_sites" {
  command = plan
  variables {
    registry       = { private_access = true }
    precreate_apps = true
    enable_apps    = false
  }
  assert {
    condition = (
      length(module.app) == 2 &&
      alltrue([for app in module.app : !app.enabled && app.vnet_image_pull_enabled])
    )
    error_message = "Prepare both sites with private image routing before either container starts."
  }
}

run "start_precreated_sites" {
  command = plan
  variables {
    registry       = { private_access = true }
    precreate_apps = true
    app_egress_ips = ["192.0.2.11"]
  }
  assert {
    condition     = length(module.app) == 2 && alltrue([for app in module.app : app.enabled && app.vnet_image_pull_enabled])
    error_message = "Enabling precreated sites must preserve private image routing on both."
  }
}

run "private_images" {
  command = plan
  variables {
    registry           = { private_access = true, vnet_cidr = "10.68.0.0/24" }
    app_service_region = "westus2"
  }
  assert {
    condition = (
      azurerm_virtual_network.registry[0].location == var.app_service_region &&
      azurerm_subnet.integration[0].address_prefixes[0] == "10.68.0.0/26" &&
      azurerm_subnet.endpoint[0].address_prefixes[0] == "10.68.0.64/26" &&
      azurerm_subnet.integration[0].delegation[0].service_delegation[0].name == "Microsoft.Web/serverFarms" &&
      length(azurerm_subnet.endpoint[0].delegation) == 0
    )
    error_message = "Create separate private endpoint and app integration subnets in the app region."
  }
  assert {
    condition     = length(module.app) == 2 && alltrue([for app in module.app : app.enabled && app.vnet_image_pull_enabled])
    error_message = "Both App Service sites must pull their images over the VNet."
  }
}

run "existing_private_registry_and_subnets" {
  command = plan
  variables {
    registry = {
      private_access     = true
      existing_id        = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.ContainerRegistry/registries/existing"
      endpoint_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/endpoint"
    }
    api_virtual_network_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/apps"
  }
  override_data {
    target = module.images.data.azapi_resource.existing
    values = {
      output = {
        sku = { name = "Premium" }
        properties = {
          loginServer         = "sharedcharts.azurecr.io"
          publicNetworkAccess = "Disabled"
          roleAssignmentMode  = "AbacRepositoryPermissions"
        }
      }
    }
  }
  assert {
    condition = (
      azurerm_role_assignment.pull.role_definition_name == "Container Registry Repository Reader" &&
      length(azurerm_virtual_network.registry) == 0 &&
      length(azurerm_subnet.integration) == 0 &&
      length(azurerm_subnet.endpoint) == 0 &&
      alltrue([for app in module.app : app.vnet_image_pull_enabled && app.virtual_network_subnet_id == var.api_virtual_network_subnet_id]) &&
      azurerm_role_assignment.pull.scope == var.registry.existing_id
    )
    error_message = "Use the supplied network and scope the app identity's pull role to the existing registry."
  }
}

run "avoid_silently_replacing_workflow_subnet" {
  command = plan
  variables {
    registry                      = { private_access = true }
    api_virtual_network_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/apps"
  }
  expect_failures = [azurerm_resource_group.test]
}

run "reject_shared_subnet" {
  command = plan
  variables {
    registry = {
      private_access     = true
      endpoint_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/apps"
    }
    api_virtual_network_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/apps"
  }
  expect_failures = [azurerm_resource_group.test]
}

run "reject_disconnected_subnets" {
  command = plan
  variables {
    registry = {
      private_access     = true
      endpoint_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/another/subnets/endpoint"
    }
    api_virtual_network_subnet_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/shared/providers/Microsoft.Network/virtualNetworks/shared/subnets/apps"
  }
  expect_failures = [azurerm_resource_group.test]
}
