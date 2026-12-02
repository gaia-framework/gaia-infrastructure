output "guest_resource_group" { value = azurerm_resource_group.guests.name }
output "guest_subnet_id" { value = module.network.subnet_ids["guests"] }
output "guest_nsg_id" { value = azurerm_network_security_group.guests.id }
output "guest_egress_ip" { value = azurerm_public_ip.egress.ip_address }
output "gallery_id" { value = azurerm_shared_image_gallery.guests.id }
output "allocator_client_id" {
  value       = try(module.allocator[0].client_id, null)
  description = "Client ID for the maintenance service account when this stack creates a federated identity."
}
