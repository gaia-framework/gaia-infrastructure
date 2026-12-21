output "id" {
  value = local.registry_id

  # Keep dependencies on the consumer group and network off the metadata read.
  # Otherwise a tag change can defer the read and replace the pull grants.
  precondition {
    condition     = !local.existing || try(lower(split("/", var.existing_id)[4]) != lower(var.resource_group_name), false)
    error_message = "Keep an existing registry outside the resource group this stack owns and deletes."
  }
  precondition {
    condition = !local.existing || try(local.private ? (
      local.metadata.sku.name == "Premium" && local.metadata.properties.publicNetworkAccess == "Disabled"
    ) : local.metadata.properties.publicNetworkAccess == "Enabled", false)
    error_message = "Match private_access to the existing registry. Private access requires Premium with public network access disabled. The stack never changes the owner's access policy."
  }
}

output "login_server" {
  value = local.existing ? local.metadata.properties.loginServer : azurerm_container_registry.this[0].login_server
  depends_on = [
    azurerm_private_endpoint.registry,
    azurerm_private_dns_zone_virtual_network_link.registry,
  ]
}

output "pull_role_name" {
  value = local.existing ? local.pull_roles[local.metadata.properties.roleAssignmentMode] : "AcrPull"
}
