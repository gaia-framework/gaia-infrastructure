output "containerapp_id" {
  value = azurerm_container_app.this.id
}
output "containerapp_fqdn" {
  value = var.enable_ingress ? azurerm_container_app.this.latest_revision_fqdn : null
}
