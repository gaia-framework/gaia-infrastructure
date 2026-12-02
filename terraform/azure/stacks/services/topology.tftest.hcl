mock_provider "azurerm" {}
mock_provider "azapi" {}
variables {
  subscription_id     = "11111111-1111-1111-1111-111111111111"
  resource_group_name = "example-services"
  location            = "eastus2"
}
run "no_optional_services" {
  command = plan
  assert {
    condition     = length(module.container_app) + length(module.mqtt) + length(module.vault) + length(module.waf) == 0 && output.mqtt_diagnostics_workspace_id == null
    error_message = "Optional services must be enabled explicitly."
  }
}

run "internal_worker_without_ingress" {
  command = plan
  variables {
    container_app = {
      name           = "gaia-worker"
      environment    = "gaia-workers"
      identity       = "gaia-worker-id"
      image          = "registry.example.com/gaia/bot:release"
      enable_ingress = false
    }
  }
  assert {
    condition     = length(module.container_app) == 1 && output.container_hostname == null
    error_message = "A background worker should have no HTTP hostname."
  }
}
