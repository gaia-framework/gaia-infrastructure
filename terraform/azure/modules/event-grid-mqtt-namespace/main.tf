data "azurerm_client_config" "current" {}

resource "azurerm_user_assigned_identity" "gateway" {
  name                = var.gateway_identity_name
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = var.tags
}

resource "azurerm_user_assigned_identity" "provisioner" {
  name                = var.provisioner_identity_name
  resource_group_name = var.resource_group_name
  location            = var.location
  tags                = var.tags
}

resource "azapi_resource" "namespace" {
  type      = "Microsoft.EventGrid/namespaces@2025-02-15"
  name      = var.name
  parent_id = "/subscriptions/${data.azurerm_client_config.current.subscription_id}/resourceGroups/${var.resource_group_name}"
  location  = var.location
  tags      = var.tags
  body = {
    sku = { name = "Standard", capacity = 1 }
    properties = {
      topicSpacesConfiguration = {
        state                                      = "Enabled"
        maximumClientSessionsPerAuthenticationName = var.maximum_client_sessions_per_authentication_name
      }
    }
  }
  response_export_values = ["properties.topicSpacesConfiguration.hostname"]
}

resource "azapi_resource" "device_clients" {
  type      = "Microsoft.EventGrid/namespaces/clientGroups@2025-02-15"
  name      = "gaia-devices"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { query = "attributes.gaiaRole = 'device'" } }
}

resource "azapi_resource" "device_uplink" {
  type      = "Microsoft.EventGrid/namespaces/topicSpaces@2025-02-15"
  name      = "gaia-device-uplink"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { topicTemplates = ["${var.topic_root}/devices/$${client.authenticationName}/up/#"] } }
}

resource "azapi_resource" "device_downlink" {
  type      = "Microsoft.EventGrid/namespaces/topicSpaces@2025-02-15"
  name      = "gaia-device-downlink"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { topicTemplates = ["${var.topic_root}/devices/$${client.authenticationName}/down/#"] } }
}

resource "azapi_resource" "gateway_uplink" {
  type      = "Microsoft.EventGrid/namespaces/topicSpaces@2025-02-15"
  name      = "gaia-gateway-uplink"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { topicTemplates = ["${var.topic_root}/devices/+/up/#"] } }
}

resource "azapi_resource" "gateway_downlink" {
  type      = "Microsoft.EventGrid/namespaces/topicSpaces@2025-02-15"
  name      = "gaia-gateway-downlink"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { topicTemplates = ["${var.topic_root}/devices/+/down/#"] } }
}

resource "azapi_resource" "device_publish" {
  type      = "Microsoft.EventGrid/namespaces/permissionBindings@2025-02-15"
  name      = "gaia-device-publish"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { clientGroupName = azapi_resource.device_clients.name, topicSpaceName = azapi_resource.device_uplink.name, permission = "Publisher" } }
}

resource "azapi_resource" "device_subscribe" {
  type      = "Microsoft.EventGrid/namespaces/permissionBindings@2025-02-15"
  name      = "gaia-device-subscribe"
  parent_id = azapi_resource.namespace.id
  body      = { properties = { clientGroupName = azapi_resource.device_clients.name, topicSpaceName = azapi_resource.device_downlink.name, permission = "Subscriber" } }
}

resource "azurerm_role_assignment" "gateway_publish" {
  scope                = azapi_resource.gateway_downlink.id
  role_definition_name = "EventGrid TopicSpaces Publisher"
  principal_id         = azurerm_user_assigned_identity.gateway.principal_id
}

resource "azurerm_role_assignment" "gateway_subscribe" {
  scope                = azapi_resource.gateway_uplink.id
  role_definition_name = "EventGrid TopicSpaces Subscriber"
  principal_id         = azurerm_user_assigned_identity.gateway.principal_id
}

resource "azurerm_role_definition" "client_provisioner" {
  name        = "${var.name} GAIA MQTT Client Provisioner"
  scope       = azapi_resource.namespace.id
  description = "Manage only Event Grid namespace MQTT client registry entries."
  permissions {
    actions = [
      "Microsoft.EventGrid/namespaces/read",
      "Microsoft.EventGrid/namespaces/clients/read",
      "Microsoft.EventGrid/namespaces/clients/write",
      "Microsoft.EventGrid/namespaces/clients/delete",
    ]
    not_actions = []
  }
  assignable_scopes = [azapi_resource.namespace.id]
}

resource "azurerm_role_assignment" "client_provisioner" {
  scope              = azapi_resource.namespace.id
  role_definition_id = azurerm_role_definition.client_provisioner.role_definition_resource_id
  principal_id       = azurerm_user_assigned_identity.provisioner.principal_id
}

resource "azurerm_role_assignment" "developer_publish" {
  count                = var.developer_principal_id == null ? 0 : 1
  scope                = azapi_resource.gateway_downlink.id
  role_definition_name = "EventGrid TopicSpaces Publisher"
  principal_id         = var.developer_principal_id
}

resource "azurerm_role_assignment" "developer_subscribe" {
  count                = var.developer_principal_id == null ? 0 : 1
  scope                = azapi_resource.gateway_uplink.id
  role_definition_name = "EventGrid TopicSpaces Subscriber"
  principal_id         = var.developer_principal_id
}

resource "azurerm_role_assignment" "developer_provision" {
  count              = var.developer_principal_id == null ? 0 : 1
  scope              = azapi_resource.namespace.id
  role_definition_id = azurerm_role_definition.client_provisioner.role_definition_resource_id
  principal_id       = var.developer_principal_id
}

resource "azurerm_monitor_diagnostic_setting" "namespace" {
  count                      = var.enable_diagnostics ? 1 : 0
  name                       = "gaia-mqtt-diagnostics"
  target_resource_id         = azapi_resource.namespace.id
  log_analytics_workspace_id = var.log_analytics_workspace_id
  enabled_log { category_group = "allLogs" }
  enabled_metric { category = "AllMetrics" }

  lifecycle {
    precondition {
      condition     = var.log_analytics_workspace_id != null
      error_message = "log_analytics_workspace_id is required when enable_diagnostics is true."
    }
  }
}

locals {
  mqtt_alerts = {
    failed_connections = {
      description = "MQTT client connections are failing."
      metric      = "Mqtt.RequestCount"
      threshold   = 0
      dimensions = [
        { name = "OperationType", values = ["CONNECT"] },
        { name = "Result", values = ["ClientError"] },
      ]
    }
    unauthorized_operations = {
      description = "MQTT authorization checks are rejecting operations."
      metric      = "Mqtt.RequestCount"
      threshold   = 0
      dimensions = [
        { name = "Error", values = ["AuthorizationError"] },
      ]
    }
    dropped_sessions = {
      description = "MQTT sessions were dropped unexpectedly."
      metric      = "Mqtt.DroppedSessions"
      threshold   = 0
      dimensions  = []
    }
    throttling = {
      description = "The MQTT namespace enforced a capacity throttle."
      metric      = "Mqtt.ThrottlingEnforcements"
      threshold   = 0
      dimensions  = []
    }
    capacity_pressure = {
      description = "MQTT traffic exceeded 80 percent of one throughput unit for five minutes."
      metric      = "Mqtt.Throughput"
      threshold   = var.capacity_pressure_bytes_per_five_minutes
      dimensions  = []
    }
  }
}

resource "azurerm_monitor_metric_alert" "mqtt" {
  for_each            = local.mqtt_alerts
  name                = "${var.name}-${replace(each.key, "_", "-")}"
  resource_group_name = var.resource_group_name
  scopes              = [azapi_resource.namespace.id]
  description         = each.value.description
  severity            = each.key == "capacity_pressure" ? 2 : 1
  frequency           = "PT1M"
  window_size         = "PT5M"

  criteria {
    metric_namespace = "Microsoft.EventGrid/namespaces"
    metric_name      = each.value.metric
    aggregation      = "Total"
    operator         = "GreaterThan"
    threshold        = each.value.threshold

    dynamic "dimension" {
      for_each = each.value.dimensions
      content {
        name     = dimension.value.name
        operator = "Include"
        values   = dimension.value.values
      }
    }
  }

  dynamic "action" {
    for_each = toset(var.alert_action_group_ids)
    content {
      action_group_id = action.value
    }
  }

  tags = var.tags
}
