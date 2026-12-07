locals {
  api  = coalesce(var.names.api, "gaia-api-${var.suffix}")
  web  = coalesce(var.names.web, "gaia-web-${var.suffix}")
  tags = var.tags
}

resource "azurerm_resource_group" "test" {
  name     = coalesce(var.names.resource_group, "rg-gaia-rebuild-${var.suffix}")
  location = var.region
  tags     = local.tags
}

module "images" {
  source = "../../modules/acr"

  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  name                = coalesce(var.names.registry, "gaiatest${var.suffix}")
  sku                 = "Basic"
  tags                = local.tags
}

module "pull_identity" {
  source              = "../../modules/managed-identity"
  tags                = var.tags
  name                = "pull-${var.suffix}"
  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
}

resource "azurerm_role_assignment" "pull" {
  role_definition_name = "AcrPull"
  principal_id         = module.pull_identity.principal_id
  principal_type       = "ServicePrincipal"
  scope                = module.images.id
}

resource "azurerm_service_plan" "apps" {
  count               = var.existing_plan_id == null ? 1 : 0
  name                = coalesce(var.names.plan, "asp-gaia-${var.suffix}")
  resource_group_name = azurerm_resource_group.test.name
  location            = coalesce(var.app_service_region, var.region)
  os_type             = "Linux"
  tags                = var.tags
  sku_name            = var.plan_sku
}

module "db" {
  source = "../../modules/postgres-flexible"

  resource_group_name    = azurerm_resource_group.test.name
  location               = var.region
  name                   = coalesce(var.names.postgres, "gaia-pg-${var.suffix}")
  database_name          = var.database_name
  administrator_login    = var.administrator_login
  administrator_password = var.db_admin_password
  zone                   = var.postgres_zone
  sku                    = var.postgres_sku
  server_version         = var.postgres_version
  storage_mb             = var.postgres_storage_mb
  backup_retention_days  = var.postgres_backup_retention_days
  tags                   = local.tags
  firewall_ips           = setunion(var.app_egress_ips, toset([var.operator_ip]))
}

module "app" {
  key_vault_reference_identity_id = each.key == "api" ? var.api_key_vault_identity_id : null
  virtual_network_subnet_id       = each.key == "api" ? var.api_virtual_network_subnet_id : null

  source              = "../../modules/appservice"
  for_each            = var.enable_apps ? toset(["api", "web"]) : toset([])
  name                = each.key == "api" ? local.api : local.web
  resource_group_name = azurerm_resource_group.test.name
  location            = coalesce(var.app_service_region, var.region)
  service_plan_id     = var.existing_plan_id != null ? var.existing_plan_id : azurerm_service_plan.apps[0].id
  pull_identity       = module.pull_identity
  health_check_path   = each.key == "api" ? "/health/ready" : "/health"
  registry_hostname   = module.images.login_server
  allowed_cidrs       = coalesce(var.site_allowed_cidrs, ["${var.operator_ip}/32"])
  image               = each.key == "api" ? var.api_image : var.web_image
  config_mount        = each.key == "api" ? var.config_mount : null
  mount_access_key    = each.key == "api" ? var.mount_access_key : null
  startup_command     = each.key == "api" ? var.api_startup_command : null
  tags                = local.tags
  settings = each.key == "api" ? merge(var.api_settings, {
    WEBSITES_PORT                             = "3001"
    POSTGRES_DATABASE_URL                     = module.db.fqdn
    POSTGRES_DATABASE_NAME                    = module.db.database_name
    POSTGRES_USER                             = var.runtime_login
    POSTGRES_DATABASE_SSL_ENABLED             = "true"
    POSTGRES_DATABASE_SSL_REJECT_UNAUTHORIZED = "true"
    DATABASE_TYPE                             = "pg"
    DATABASE_MIGRATIONS_MODE                  = "validate"
    REDIS_ENABLED                             = "false"
    GAIA_DEPLOYMENT_MODE                      = "standalone"
    GAIA_PROCESS_ROLE                         = "combined"
    API_BASE_URL                              = "https://${local.api}.azurewebsites.net"
    JWT_ISSUER                                = "https://${local.api}.azurewebsites.net"
    FRONTEND_BASE_URL                         = "https://${local.web}.azurewebsites.net"
    FRONTEND_ALLOWED_URLS                     = "https://${local.web}.azurewebsites.net"
    ALLOWED_ORIGINS                           = "https://${local.web}.azurewebsites.net"
    AUTH_CLIENT_WEB_ALLOWED_ORIGIN_PRIMARY    = "https://${local.web}.azurewebsites.net"
    WEBAUTHN_ORIGIN_PRIMARY                   = "https://${local.web}.azurewebsites.net"
    WEBAUTHN_RP_ID                            = "${local.web}.azurewebsites.net"
    }) : merge({
    WEBSITES_PORT      = "80"
    SERVER_NAME        = "${local.web}.azurewebsites.net"
    API_URL            = "https://${local.api}.azurewebsites.net"
    VITE_API_BASE_URL  = "https://${local.api}.azurewebsites.net"
    VITE_API_BASE_PATH = "/api/v1"
  }, var.web_settings)
  depends_on = [azurerm_role_assignment.pull]
}
