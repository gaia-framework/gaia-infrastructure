resource "azurerm_postgresql_flexible_server" "db" {
  zone                   = var.zone
  tags                   = var.tags
  name                   = var.name
  resource_group_name    = var.resource_group_name
  location               = var.location
  version                = var.server_version
  sku_name               = var.sku
  storage_mb             = var.storage_mb
  administrator_login    = var.administrator_login
  administrator_password = var.administrator_password
  backup_retention_days  = var.backup_retention_days
}
resource "azurerm_postgresql_flexible_server_database" "gaia" {
  name      = var.database_name
  server_id = azurerm_postgresql_flexible_server.db.id
  charset   = "UTF8"
  collation = "en_US.utf8"
}
resource "azurerm_postgresql_flexible_server_configuration" "extensions" {
  name      = "azure.extensions"
  server_id = azurerm_postgresql_flexible_server.db.id
  value     = "VECTOR,UUID-OSSP"
}
resource "azurerm_postgresql_flexible_server_firewall_rule" "allowed" {
  for_each         = var.firewall_ips
  name             = "client-${replace(each.value, ".", "-")}"
  server_id        = azurerm_postgresql_flexible_server.db.id
  start_ip_address = each.value
  end_ip_address   = each.value
}
