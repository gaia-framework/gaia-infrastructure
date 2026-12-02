variable "enable_secrets_store_csi" {
  description = "Install the AKS Secrets Store CSI add-on with secret rotation."
  type        = bool
  default     = false
}
variable "vault_reader" {
  description = "Optional vault-wide reader for trusted secret provisioners and their explicit service accounts. Use csi_reader for an application that only reads one secret."
  type = object({
    name     = string
    vault_id = string
    service_accounts = map(object({
      namespace = string
      name      = string
    }))
  })
  default = null
  validation {
    condition     = var.vault_reader == null ? true : length(var.vault_reader.service_accounts) > 0
    error_message = "Specify at least one namespaced service account for the vault reader."
  }
}
module "vault_reader" {
  count               = var.vault_reader == null ? 0 : 1
  source              = "../../modules/managed-identity"
  name                = var.vault_reader.name
  location            = var.region
  resource_group_name = azurerm_resource_group.test.name
  tags                = var.tags
  federations = { for key, sa in var.vault_reader.service_accounts : key => {
    issuer  = module.aks.oidc_issuer_url
    subject = "system:serviceaccount:${sa.namespace}:${sa.name}"
  } }
}
resource "azurerm_role_assignment" "vault_reader" {
  count                = var.vault_reader == null ? 0 : 1
  principal_id         = module.vault_reader[0].principal_id
  principal_type       = "ServicePrincipal"
  role_definition_name = "Key Vault Secrets User"
  scope                = var.vault_reader.vault_id
}
output "vault_reader_client_id" { value = try(module.vault_reader[0].client_id, null) }
# A CSI consumer authenticates as its pod's service account. Keep its principal
# separate from the ESO provisioner and grant a single versionless secret scope.
variable "csi_reader" {
  description = "Optional CSI pod identity limited to a single existing Key Vault secret."
  type = object({
    name            = string
    secret_id       = string
    namespace       = string
    service_account = string
  })
  default = null
  validation {
    condition     = var.csi_reader == null ? true : can(regex("(?i)^/subscriptions/[^/]+/resourcegroups/[^/]+/providers/microsoft.keyvault/vaults/[^/]+/secrets/[a-z0-9-]+$", var.csi_reader.secret_id))
    error_message = "Supply the versionless Azure resource ID of one Key Vault secret."
  }
}
module "csi_reader" {
  count               = var.csi_reader == null ? 0 : 1
  source              = "../../modules/managed-identity"
  name                = var.csi_reader.name
  location            = var.region
  resource_group_name = azurerm_resource_group.test.name
  tags                = var.tags
  federations = { csi = {
    issuer  = module.aks.oidc_issuer_url
    subject = "system:serviceaccount:${var.csi_reader.namespace}:${var.csi_reader.service_account}"
  } }
}
resource "azurerm_role_assignment" "csi_reader" {
  count                = var.csi_reader == null ? 0 : 1
  principal_id         = module.csi_reader[0].principal_id
  principal_type       = "ServicePrincipal"
  role_definition_name = "Key Vault Secrets User"
  scope                = var.csi_reader.secret_id
}
output "csi_reader_client_id" { value = try(module.csi_reader[0].client_id, null) }

variable "gateway_waf" {
  description = "Optional regional WAF for the enabled Azure gateways."
  type = object({
    name = string
    custom_rules = optional(list(object({
      name      = string
      priority  = number
      rule_type = string
      action    = string
      match_conditions = list(object({
        match_variables    = object({ variable_name = string })
        operator           = string
        match_values       = list(string)
        negation_condition = optional(bool, false)
      }))
    })), [])
  })
  default = null
}
module "gateway_waf" {
  count               = var.gateway_waf == null ? 0 : 1
  source              = "../../modules/waf"
  name                = var.gateway_waf.name
  location            = var.region
  resource_group_name = azurerm_resource_group.test.name
  tags                = var.tags
  custom_rules        = var.gateway_waf.custom_rules
  gateway             = contains(var.gateway_modes, "byo") ? { name = "waf", id = module.byo[0].id } : null
}
resource "azurerm_role_assignment" "waf_controller" {
  count                = var.gateway_waf != null && length(var.gateway_modes) > 0 ? 1 : 0
  principal_id         = azurerm_user_assigned_identity.controller[0].principal_id
  principal_type       = "ServicePrincipal"
  role_definition_name = "Network Contributor"
  scope                = module.gateway_waf[0].waf_policy_id
}
output "gateway_waf_id" { value = try(module.gateway_waf[0].waf_policy_id, null) }
