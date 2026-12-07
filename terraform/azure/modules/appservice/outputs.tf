output "outbound_ips" { value = distinct(compact(azurerm_linux_web_app.app.outbound_ip_address_list)) }
output "hostname" { value = azurerm_linux_web_app.app.default_hostname }
