variable "argocd_registry_reader" {
  description = "Optional workload identity for the trusted Argo CD repo-server to pull charts from this stack's ACR."
  type = object({
    identity_name   = string
    namespace       = optional(string, "argocd")
    service_account = optional(string, "argocd-repo-server")
  })
  default = null
}

module "argocd_registry_reader" {
  count               = var.argocd_registry_reader == null ? 0 : 1
  source              = "../../modules/managed-identity"
  name                = var.argocd_registry_reader.identity_name
  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  tags                = var.tags
  federations = {
    repo-server = {
      issuer  = module.aks.oidc_issuer_url
      subject = "system:serviceaccount:${var.argocd_registry_reader.namespace}:${var.argocd_registry_reader.service_account}"
    }
  }
}

resource "azurerm_role_assignment" "argocd_pull" {
  count                = var.argocd_registry_reader == null ? 0 : 1
  scope                = module.images.id
  role_definition_name = module.images.pull_role_name
  principal_id         = module.argocd_registry_reader[0].principal_id
  principal_type       = "ServicePrincipal"
}

output "argocd_registry_reader_client_id" {
  value = try(module.argocd_registry_reader[0].client_id, null)
}
