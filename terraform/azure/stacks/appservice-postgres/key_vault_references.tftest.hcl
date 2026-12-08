mock_provider "azurerm" {}

variables {
  name                = "gaia-fixture-api"
  resource_group_name = "gaia-fixture"
  location            = "eastus"
  service_plan_id     = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-fixture/providers/Microsoft.Web/serverFarms/plan"
  registry_hostname   = "fixture.azurecr.io"
  image               = "api:fixture"
  health_check_path   = "/health"
  allowed_cidrs       = ["192.0.2.10/32"]
  pull_identity = {
    id        = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-fixture/providers/Microsoft.ManagedIdentity/userAssignedIdentities/registry"
    client_id = "22222222-2222-2222-2222-222222222222"
  }
  settings = {}
}

run "ordinary_site_uses_only_its_registry_identity" {
  command = plan
  module { source = "../../modules/appservice" }
  assert {
    condition     = azurerm_linux_web_app.app.identity[0].identity_ids == toset([var.pull_identity.id]) && azurerm_linux_web_app.app.virtual_network_subnet_id == null
    error_message = "A site without Key Vault references should retain only the registry identity."
  }
}

run "api_uses_dedicated_identity_for_temporal_secret" {
  command = plan
  module { source = "../../modules/appservice" }
  variables {
    key_vault_reference_identity_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-fixture/providers/Microsoft.ManagedIdentity/userAssignedIdentities/api-secrets"
    virtual_network_subnet_id       = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-fixture/providers/Microsoft.Network/virtualNetworks/workflows/subnets/apps"
    settings = {
      WORKFLOWS_TEMPORAL_CLOUD_API_KEY = "@Microsoft.KeyVault(SecretUri=https://fixture.vault.azure.net/secrets/temporal)"
    }
  }
  assert {
    condition = (
      azurerm_linux_web_app.app.key_vault_reference_identity_id == var.key_vault_reference_identity_id &&
      azurerm_linux_web_app.app.virtual_network_subnet_id == var.virtual_network_subnet_id &&
      azurerm_linux_web_app.app.identity[0].identity_ids == toset([var.pull_identity.id, var.key_vault_reference_identity_id]) &&
      azurerm_linux_web_app.app.site_config[0].container_registry_managed_identity_client_id == var.pull_identity.client_id &&
      azurerm_linux_web_app.app.app_settings["WORKFLOWS_TEMPORAL_CLOUD_API_KEY"] == var.settings["WORKFLOWS_TEMPORAL_CLOUD_API_KEY"]
    )
    error_message = "The API must resolve the Temporal reference using its attached Key Vault identity and pull images using its registry identity."
  }
}

run "database_firewall_receives_only_real_egress_addresses" {
  command = apply
  module { source = "../../modules/appservice" }
  override_resource {
    target = azurerm_linux_web_app.app
    values = { outbound_ip_address_list = ["192.0.2.4", "", "192.0.2.5", "192.0.2.4"] }
  }
  assert {
    condition     = output.outbound_ips == tolist(["192.0.2.4", "192.0.2.5"])
    error_message = "An empty or duplicate App Service address must not produce a database firewall rule."
  }
}
