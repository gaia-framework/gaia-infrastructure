output "container_hostname" { value = try(module.container_app[0].containerapp_fqdn, null) }
output "container_identity_principal_id" { value = try(module.identity[0].principal_id, null) }
output "vault_uri" { value = try(module.vault[0].uri, null) }
output "waf_policy_id" { value = try(module.waf[0].waf_policy_id, null) }
output "mqtt" {
  value = try({
    hostname              = module.mqtt[0].mqtt_hostname
    namespace_id          = module.mqtt[0].namespace_resource_id
    gateway_client_id     = module.mqtt[0].gateway_identity_client_id
    provisioner_client_id = module.mqtt[0].provisioner_identity_client_id
  }, null)
}

output "mqtt_diagnostics_workspace_id" {
  description = "Log Analytics workspace receiving Event Grid namespace diagnostics, when enabled."
  value       = one(module.mqtt[*].diagnostics_workspace_id)
}
