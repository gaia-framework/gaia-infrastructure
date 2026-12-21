locals {
  http_ingress                    = var.enable_ingress && var.ingress_transport != "tcp"
  default_client_certificate_mode = local.http_ingress && !var.ingress_external_enabled ? "require" : null
}

resource "azurerm_container_app_environment" "this" {
  count               = var.existing_environment_id == null ? 1 : 0
  tags                = var.tags
  name                = var.environment_name
  location            = var.location
  resource_group_name = var.resource_group_name
}

resource "azurerm_container_app" "this" {
  name                         = var.containerapp_name
  container_app_environment_id = var.existing_environment_id != null ? var.existing_environment_id : azurerm_container_app_environment.this[0].id
  resource_group_name          = var.resource_group_name
  revision_mode                = var.revision_mode
  tags                         = var.tags

  identity {
    type         = "UserAssigned"
    identity_ids = [var.containerapp_identity_resource_id]
  }

  dynamic "secret" {
    for_each = var.key_vault_secrets
    content {
      name                = secret.key
      identity            = var.containerapp_identity_resource_id
      key_vault_secret_id = secret.value.uri
    }
  }
  template {
    container {
      name   = var.container_name
      image  = var.image
      cpu    = var.cpu
      memory = var.memory

      dynamic "env" {
        for_each = var.key_vault_secrets
        content {
          name        = env.value.env
          secret_name = env.key
        }
      }
      dynamic "env" {
        for_each = var.env_vars
        content {
          name  = env.key
          value = env.value
        }
      }
    }
    min_replicas = var.min_replicas
    max_replicas = var.max_replicas
  }

  lifecycle {
    precondition {
      condition     = var.client_certificate_mode == null || local.http_ingress
      error_message = "client_certificate_mode needs HTTP ingress. Omit it for a worker without ingress or for TCP."
    }
  }

  dynamic "ingress" {
    for_each = var.enable_ingress ? [1] : []
    content {
      external_enabled        = var.ingress_external_enabled
      target_port             = var.ingress_target_port
      transport               = var.ingress_transport
      client_certificate_mode = var.client_certificate_mode != null ? var.client_certificate_mode : local.default_client_certificate_mode
      traffic_weight {
        percentage      = 100
        latest_revision = true
      }
    }
  }

  dynamic "registry" {
    for_each = var.acr_login_server == null ? [] : [var.acr_login_server]
    content {
      server   = registry.value
      identity = var.containerapp_identity_resource_id
    }
  }
}
