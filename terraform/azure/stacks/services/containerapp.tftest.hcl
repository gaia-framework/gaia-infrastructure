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
      azurerm_container_app.this.ingress[0].client_certificate_mode == "require"
    )
    error_message = "Internal HTTP ingress must require a client certificate by default."
  }
}

run "internal_http2_with_null_mode" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables {
    ingress_transport       = "http2"
    client_certificate_mode = null
  }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == "require"
    error_message = "A null mode forwarded by the services stack must keep the internal HTTP default."
  }
}

run "default_external_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { ingress_external_enabled = true }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == null
    error_message = "External HTTP ingress must leave certificate handling unset unless configured."
  }
}

run "worker_without_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { enable_ingress = false }
  assert {
    condition     = length(azurerm_container_app.this.ingress) == 0
    error_message = "An outbound worker must not acquire an ingress endpoint."
  }
}

run "default_tcp_ingress" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { ingress_transport = "tcp" }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == null
    error_message = "Raw TCP must not receive an HTTP certificate policy."
  }
}

run "internal_accept_during_rollout" {
  command = plan
  module { source = "../../modules/containerapp" }
  variables { client_certificate_mode = "accept" }
  assert {
    condition     = azurerm_container_app.this.ingress[0].client_certificate_mode == "accept"
    error_message = "An explicit rollout policy must override the internal default."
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
