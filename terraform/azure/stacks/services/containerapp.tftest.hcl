mock_provider "azurerm" {}
mock_provider "azapi" {}

variables {
  resource_group_name               = "example-services"
  location                          = "eastus2"
  containerapp_name                 = "gaia-example"
  environment_name                  = "gaia-environment"
  containerapp_identity_resource_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-services/providers/Microsoft.ManagedIdentity/userAssignedIdentities/app"
  container_name                    = "app"
  image                             = "registry.example.com/gaia/example:release"
}

run "default_internal_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  assert {
    condition = (
      !azurerm_container_app.this.ingress[0].external_enabled &&
      azurerm_container_app.this.ingress[0].client_certificate_mode == null
    )
    error_message = "Keep existing apps internal and leave their certificate setting unset."
  }
}

run "external_accept" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables {
    ingress_external_enabled = true
    client_certificate_mode  = "accept"
  }
  assert {
    condition = (
      azurerm_container_app.this.ingress[0].external_enabled &&
      azurerm_container_app.this.ingress[0].client_certificate_mode == "accept"
    )
    error_message = "An external app can accept optional certificates."
  }
}

run "internal_require" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { client_certificate_mode = "require" }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == "require"
    error_message = "An internal app can require certificates."
  }
}

run "explicit_ignore" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { client_certificate_mode = "ignore" }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == "ignore"
    error_message = "Operators can explicitly disable certificate forwarding."
  }
}

run "unknown_mode" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { client_certificate_mode = "required" }
  expect_failures = [var.client_certificate_mode]
}

run "no_http_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables {
    enable_ingress          = false
    client_certificate_mode = "require"
  }
  expect_failures = [azurerm_container_app.this]
}

run "tcp_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables {
    ingress_transport       = "tcp"
    client_certificate_mode = "accept"
  }
  expect_failures = [azurerm_container_app.this]
}
