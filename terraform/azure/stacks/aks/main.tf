resource "azurerm_resource_group" "test" {
  lifecycle {
    precondition {
      condition     = var.workspace_node_pool == null || var.network_policy != null
      error_message = "Set network_policy to calico or azure when enabling workspace_node_pool so AKS enforces workspace NetworkPolicies."
    }
    precondition {
      condition     = var.gateway_waf == null || length(var.gateway_modes) > 0
      error_message = "Select a gateway mode to attach gateway_waf, or use the services stack for a standalone policy."
    }
    precondition {
      condition     = var.registry.existing_id == null || var.names.registry == null
      error_message = "Set names.registry only when creating a registry. Omit it when using registry.existing_id."
    }
    precondition {
      condition = var.registry.existing_id == null ? true : !startswith(
        lower(var.registry.existing_id),
        lower("/subscriptions/${var.subscription_id}/resourceGroups/${local.nodes_rg}/")
      )
      error_message = "Keep an existing registry outside the AKS-managed node resource group."
    }
  }
  name     = coalesce(var.names.resource_group, "rg-gaia-gateways-${var.suffix}")
  location = var.region
  tags     = var.tags
}

module "network" {
  source              = "../../modules/network"
  name                = coalesce(var.names.network, "cluster")
  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  address_space       = [var.vnet_cidr]
  subnets = merge({
    nodes = { name = lookup(var.names.subnets, "nodes", "nodes"), prefixes = [var.node_subnet_cidr] }
    }, { for mode in var.gateway_modes : mode => {
      name               = lookup(var.names.subnets, mode, mode)
      prefixes           = [var.gateway_subnets[mode]]
      gateway_delegation = true
    } },
    var.registry.private_access ? {
      registry = { name = lookup(var.names.subnets, "registry", "registry"), prefixes = [var.registry.endpoint_subnet_cidr] }
    } : {}
  )
  tags = var.tags
}

module "cluster_identity" {
  source              = "../../modules/managed-identity"
  tags                = var.tags
  name                = coalesce(var.names.cluster_identity, "cluster")
  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
}

resource "azurerm_role_assignment" "network" {
  principal_id         = module.cluster_identity.principal_id
  role_definition_name = "Network Contributor"
  scope                = module.network.subnet_ids["nodes"]
}

module "aks" {
  source                   = "../../modules/aks"
  enable_secrets_store_csi = var.enable_secrets_store_csi
  network_policy           = var.network_policy

  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  aks_cluster_name    = local.cluster
  node_resource_group = local.nodes_rg
  dns_prefix          = local.cluster
  identity_id         = module.cluster_identity.id
  authorized_cidrs    = ["${var.operator_ip}/32"]
  aks_subnet_id       = module.network.subnet_ids["nodes"]
  node_count          = var.node_count
  user_node_pools     = local.workspace_pools
  node_vm_size        = var.vm_size
  dns_service_ip      = var.dns_service_ip
  service_cidr        = var.service_cidr
  tags                = var.tags
  depends_on          = [azurerm_role_assignment.network]
}

module "images" {
  source = "../../modules/acr"

  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  name                = coalesce(var.names.registry, "gaiagate${var.suffix}")
  existing_id         = var.registry.existing_id
  sku                 = var.registry.private_access ? "Premium" : "Basic"
  private_endpoint = var.registry.private_access ? {
    subnet_id          = module.network.subnet_ids["registry"]
    virtual_network_id = module.network.id
  } : null
  tags = var.tags
}

resource "azurerm_role_assignment" "pull" {
  principal_id         = module.aks.kubelet_object_id
  role_definition_name = module.images.pull_role_name
  scope                = module.images.id
}

resource "azurerm_user_assigned_identity" "controller" {
  count               = length(var.gateway_modes) > 0 ? 1 : 0
  name                = coalesce(var.names.controller_identity, "alb-controller")
  location            = var.region
  resource_group_name = azurerm_resource_group.test.name
}

resource "azurerm_federated_identity_credential" "controller" {
  count     = length(var.gateway_modes) > 0 ? 1 : 0
  name      = "controller"
  parent_id = azurerm_user_assigned_identity.controller[0].id
  issuer    = module.aks.oidc_issuer_url
  subject   = "system:serviceaccount:azure-alb-system:alb-controller-sa"
  audience  = ["api://AzureADTokenExchange"]
}

resource "azurerm_role_assignment" "controller" {
  for_each             = merge(length(var.gateway_modes) > 0 ? { node_reader = "Reader" } : {}, contains(var.gateway_modes, "managed") ? { node_gateway = "AppGw for Containers Configuration Manager" } : {}, contains(var.gateway_modes, "byo") ? { byo_gateway = "AppGw for Containers Configuration Manager" } : {})
  principal_id         = azurerm_user_assigned_identity.controller[0].principal_id
  role_definition_name = each.value
  scope                = each.key == "byo_gateway" ? module.byo[0].id : module.aks.node_resource_group_id
}

resource "azurerm_role_assignment" "join_subnet" {
  for_each             = var.gateway_modes
  principal_id         = azurerm_user_assigned_identity.controller[0].principal_id
  role_definition_name = "Network Contributor"
  scope                = module.network.subnet_ids[each.key]
}

module "byo" {
  source              = "../../modules/agc"
  count               = contains(var.gateway_modes, "byo") ? 1 : 0
  resource_group_name = azurerm_resource_group.test.name
  location            = var.region
  agc_name            = coalesce(var.names.gateway, "gaia-byo")
  agc_subnet_id       = module.network.subnet_ids["byo"]
  tags                = var.tags
}

locals {
  workspace_pools = [
    for pool in var.workspace_node_pool[*] : merge(pool, { auto_scaling_enabled = false })
  ]
  cluster  = coalesce(var.names.cluster, "gaia-${var.suffix}")
  nodes_rg = coalesce(var.names.nodes_rg, "rg-gaia-gateway-nodes-${var.suffix}")
}
