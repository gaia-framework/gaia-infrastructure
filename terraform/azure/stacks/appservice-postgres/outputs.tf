output "api_outbound_ips" {
  value = try(module.app["api"].outbound_ips, [])
}

output "database_host" { value = module.db.fqdn }

output "registry_hostname" { value = module.images.login_server }

output "sites" { value = { for key, site in module.app : key => site.hostname } }
