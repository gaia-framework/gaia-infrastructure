locals {
  mqtt_diagnostics = try(var.mqtt.diagnostics, null)
  mqtt_workspace   = try(local.mqtt_diagnostics.workspace, null)
  mqtt_workspace_id = local.mqtt_workspace == null ? try(local.mqtt_diagnostics.existing_workspace_id, null) : (
    azurerm_log_analytics_workspace.mqtt[0].id
  )
}

resource "azurerm_log_analytics_workspace" "mqtt" {
  count               = local.mqtt_workspace == null ? 0 : 1
  name                = local.mqtt_workspace.name
  location            = azurerm_resource_group.services.location
  resource_group_name = azurerm_resource_group.services.name
  sku                 = "PerGB2018"
  retention_in_days   = local.mqtt_workspace.retention_in_days
  tags                = var.tags
}
