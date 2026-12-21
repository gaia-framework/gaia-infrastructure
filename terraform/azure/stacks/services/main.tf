data "azurerm_client_config" "current" {}

resource "azurerm_resource_group" "services" {
  name     = var.resource_group_name
  location = var.location
  tags     = var.tags
}

module "vault" {
  source                   = "../../modules/keyvault"
  count                    = var.vault == null ? 0 : 1
  name                     = var.vault.name
  resource_group_name      = azurerm_resource_group.services.name
  location                 = var.location
  tenant_id                = data.azurerm_client_config.current.tenant_id
  allowed_ips              = var.vault.allowed_ips
  purge_protection_enabled = var.vault.purge_protection
  tags                     = var.tags
}

module "mqtt" {
  source                     = "../../modules/event-grid-mqtt-namespace"
  count                      = var.mqtt == null ? 0 : 1
  name                       = var.mqtt.name
  resource_group_name        = azurerm_resource_group.services.name
  location                   = var.location
  gateway_identity_name      = var.mqtt.gateway_identity
  provisioner_identity_name  = var.mqtt.provisioner_identity
  enable_diagnostics         = local.mqtt_diagnostics != null
  log_analytics_workspace_id = local.mqtt_workspace_id
  tags                       = var.tags
}

module "waf" {
  source              = "../../modules/waf"
  count               = var.waf == null ? 0 : 1
  name                = var.waf.name
  gateway             = var.waf.gateway
  resource_group_name = azurerm_resource_group.services.name
  location            = var.location
  tags                = var.tags
}

module "identity" {
  source              = "../../modules/managed-identity"
  count               = var.container_app == null ? 0 : 1
  name                = var.container_app.identity
  location            = var.location
  resource_group_name = azurerm_resource_group.services.name
  tags                = var.tags
}

module "container_app" {
  source                            = "../../modules/containerapp"
  count                             = var.container_app == null ? 0 : 1
  containerapp_name                 = var.container_app.name
  container_name                    = "app"
  environment_name                  = var.container_app.environment
  existing_environment_id           = var.container_app.existing_environment_id
  containerapp_identity_resource_id = module.identity[0].id
  image                             = var.container_app.image
  acr_login_server                  = try(var.container_app.registry.hostname, null)
  ingress_target_port               = var.container_app.target_port
  ingress_external_enabled          = var.container_app.external
  enable_ingress                    = var.container_app.enable_ingress
  client_certificate_mode           = var.container_app.client_certificate_mode
  key_vault_secrets                 = var.container_app.key_vault_secrets
  depends_on                        = [azurerm_role_assignment.container_pull, azurerm_role_assignment.container_secrets]
  env_vars                          = var.container_app.env
  resource_group_name               = azurerm_resource_group.services.name
  location                          = var.location
  tags                              = var.tags
}

resource "azurerm_role_assignment" "container_pull" {
  count                = try(var.container_app.registry, null) == null ? 0 : 1
  scope                = var.container_app.registry.id
  principal_id         = module.identity[0].principal_id
  principal_type       = "ServicePrincipal"
  role_definition_name = "AcrPull"
}

resource "azurerm_role_assignment" "container_secrets" {
  for_each             = var.container_app == null ? toset([]) : var.container_app.secret_read_scopes
  scope                = each.key
  principal_id         = module.identity[0].principal_id
  principal_type       = "ServicePrincipal"
  role_definition_name = "Key Vault Secrets User"
}
