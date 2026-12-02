mock_provider "azurerm" {}
mock_provider "azapi" {}

variables {
  subscription_id     = "11111111-1111-1111-1111-111111111111"
  resource_group_name = "example-services"
  location            = "eastus2"
}

run "default_without_diagnostics" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
    }
  }
  assert {
    condition     = length(azurerm_log_analytics_workspace.mqtt) == 0 && output.mqtt_diagnostics_workspace_id == null
    error_message = "Enabling the broker alone must not enable diagnostics."
  }
}

run "reuse_workspace" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
      diagnostics = {
        existing_workspace_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/observability/providers/Microsoft.OperationalInsights/workspaces/shared-logs"
      }
    }
  }
  assert {
    condition     = length(azurerm_log_analytics_workspace.mqtt) == 0
    error_message = "The external workspace must remain outside this stack's ownership."
  }
  assert {
    condition     = output.mqtt_diagnostics_workspace_id == var.mqtt.diagnostics.existing_workspace_id
    error_message = "The namespace diagnostic setting must target the supplied workspace."
  }
}

run "create_workspace" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
      diagnostics          = { workspace = { name = "example-mqtt-logs" } }
    }
  }
  assert {
    condition     = one(azurerm_log_analytics_workspace.mqtt).name == "example-mqtt-logs" && one(azurerm_log_analytics_workspace.mqtt).retention_in_days == 30
    error_message = "Create one named workspace with the default retention."
  }
}

run "missing_destination" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
      diagnostics          = {}
    }
  }
  expect_failures = [var.mqtt]
}

run "conflicting_destinations" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
      diagnostics = {
        existing_workspace_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/observability/providers/Microsoft.OperationalInsights/workspaces/shared-logs"
        workspace             = { name = "example-mqtt-logs" }
      }
    }
  }
  expect_failures = [var.mqtt]
}

run "invalid_external_id" {
  command = plan
  variables {
    mqtt = {
      name                 = "example-mqtt"
      gateway_identity     = "example-gateway"
      provisioner_identity = "example-provisioner"
      diagnostics          = { existing_workspace_id = "example-mqtt-logs" }
    }
  }
  expect_failures = [var.mqtt]
}
