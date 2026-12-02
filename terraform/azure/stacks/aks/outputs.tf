output "controller_client_id" { value = try(azurerm_user_assigned_identity.controller[0].client_id, null) }

output "byo_id" { value = try(module.byo[0].id, null) }

output "byo_frontend" { value = try(module.byo[0].frontend, null) }

output "managed_subnet" { value = try(module.network.subnet_ids["managed"], null) }

output "registry" { value = module.images.login_server }

output "cluster" { value = local.cluster }

output "oidc_issuer_url" { value = module.aks.oidc_issuer_url }
