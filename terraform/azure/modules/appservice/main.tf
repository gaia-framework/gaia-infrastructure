resource "azurerm_linux_web_app" "app" {
  name                                           = var.name
  resource_group_name                            = var.resource_group_name
  location                                       = var.location
  service_plan_id                                = var.service_plan_id
  enabled                                        = var.enabled
  https_only                                     = true
  ftp_publish_basic_authentication_enabled       = false
  webdeploy_publish_basic_authentication_enabled = false
  key_vault_reference_identity_id                = var.key_vault_reference_identity_id
  virtual_network_subnet_id                      = var.virtual_network_subnet_id
  vnet_image_pull_enabled                        = var.vnet_image_pull_enabled
  identity {
    type         = "UserAssigned"
    identity_ids = distinct(compact([var.pull_identity.id, var.key_vault_reference_identity_id]))
  }
  tags = var.tags
  site_config {
    app_command_line                              = var.startup_command
    websockets_enabled                            = var.websockets_enabled
    always_on                                     = true
    ftps_state                                    = "Disabled"
    minimum_tls_version                           = "1.2"
    health_check_path                             = var.health_check_path
    health_check_eviction_time_in_min             = 5
    container_registry_use_managed_identity       = true
    container_registry_managed_identity_client_id = var.pull_identity.client_id
    scm_use_main_ip_restriction                   = true
    ip_restriction_default_action                 = "Deny"
    dynamic "ip_restriction" {
      for_each = { for index, cidr in var.allowed_cidrs : cidr => index }
      content {
        name       = "allowed-${ip_restriction.value}"
        priority   = 100 + ip_restriction.value
        action     = "Allow"
        ip_address = ip_restriction.key
      }
    }
    application_stack {
      docker_registry_url = "https://${var.registry_hostname}"
      docker_image_name   = var.image
    }
  }

  lifecycle {
    precondition {
      condition     = !var.vnet_image_pull_enabled || var.virtual_network_subnet_id != null
      error_message = "Pulling images through a VNet requires App Service subnet integration."
    }
    precondition {
      condition     = (var.config_mount == null) == (var.mount_access_key == null)
      error_message = "Configure the storage mount and its access key together."
    }
  }

  dynamic "storage_account" {
    for_each = var.config_mount == null ? [] : [var.config_mount]
    content {
      name         = storage_account.value.name
      type         = storage_account.value.type
      account_name = storage_account.value.account_name
      share_name   = storage_account.value.share_name
      mount_path   = storage_account.value.mount_path
      access_key   = var.mount_access_key
    }
  }
  app_settings = var.settings
}
