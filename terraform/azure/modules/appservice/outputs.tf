output "enabled" { value = azurerm_linux_web_app.app.enabled }
output "outbound_ips" { value = distinct(compact(azurerm_linux_web_app.app.outbound_ip_address_list)) }
output "hostname" { value = azurerm_linux_web_app.app.default_hostname }
output "key_vault_reference_identity_id" {
  description = "Explicit user-assigned identity used for Key Vault references, when configured."
  value       = var.key_vault_reference_identity_id == null ? null : azurerm_linux_web_app.app.key_vault_reference_identity_id
}
output "virtual_network_subnet_id" { value = azurerm_linux_web_app.app.virtual_network_subnet_id }
output "vnet_image_pull_enabled" { value = azurerm_linux_web_app.app.vnet_image_pull_enabled }
