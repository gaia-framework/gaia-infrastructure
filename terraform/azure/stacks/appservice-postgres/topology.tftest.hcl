mock_provider "azurerm" {}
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
    condition     = length(module.app) == 0 && length(azurerm_service_plan.apps) == 1
    error_message = "Bootstrap should prepare one shared plan before images are published."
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
}
