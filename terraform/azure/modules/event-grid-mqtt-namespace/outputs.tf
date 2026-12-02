output "namespace_resource_id" { value = azapi_resource.namespace.id }
output "mqtt_hostname" { value = azapi_resource.namespace.output.properties.topicSpacesConfiguration.hostname }
output "gateway_identity_client_id" { value = azurerm_user_assigned_identity.gateway.client_id }
output "gateway_identity_principal_id" { value = azurerm_user_assigned_identity.gateway.principal_id }
output "provisioner_identity_client_id" { value = azurerm_user_assigned_identity.provisioner.client_id }
output "provisioner_identity_principal_id" { value = azurerm_user_assigned_identity.provisioner.principal_id }

output "diagnostics_workspace_id" {
  description = "Workspace targeted by the namespace diagnostic setting, or null when disabled."
  value       = one(azurerm_monitor_diagnostic_setting.namespace[*].log_analytics_workspace_id)
}
