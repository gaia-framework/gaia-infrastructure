resource "azurerm_kubernetes_cluster" "this" {
  name                = var.aks_cluster_name
  location            = var.location
  resource_group_name = var.resource_group_name
  node_resource_group = var.node_resource_group
  dns_prefix          = var.dns_prefix
  kubernetes_version  = var.kubernetes_version
  sku_tier            = var.sku_tier

  default_node_pool {
    name                        = var.node_pool_name
    node_count                  = var.auto_scaling_enabled ? null : var.node_count
    vm_size                     = var.node_vm_size
    os_disk_size_gb             = var.os_disk_size_gb
    type                        = "VirtualMachineScaleSets"
    auto_scaling_enabled        = var.auto_scaling_enabled
    min_count                   = var.auto_scaling_enabled ? var.min_count : null
    max_count                   = var.auto_scaling_enabled ? var.max_count : null
    vnet_subnet_id              = var.aks_subnet_id
    max_pods                    = var.max_pods
    temporary_name_for_rotation = "tempnp01"
    upgrade_settings {
      max_surge = "10%"
    }
  }

  identity {
    type         = "UserAssigned"
    identity_ids = [var.identity_id]
  }

  api_server_access_profile { authorized_ip_ranges = var.authorized_cidrs }

  oidc_issuer_enabled       = true
  workload_identity_enabled = true
  dynamic "key_vault_secrets_provider" {
    for_each = var.enable_secrets_store_csi ? [true] : []
    content {
      secret_rotation_enabled = true
    }
  }

  network_profile {
    network_plugin = var.network_plugin
    network_policy = var.network_policy
    dns_service_ip = var.dns_service_ip
    service_cidr   = var.service_cidr
    outbound_type  = var.outbound_type
  }

  tags = var.tags
}

resource "azurerm_kubernetes_cluster_node_pool" "user" {
  for_each                    = { for pool in var.user_node_pools : pool.name => pool }
  name                        = each.value.name
  kubernetes_cluster_id       = azurerm_kubernetes_cluster.this.id
  vm_size                     = each.value.vm_size
  node_count                  = each.value.auto_scaling_enabled ? null : each.value.node_count
  os_disk_size_gb             = each.value.os_disk_size_gb
  vnet_subnet_id              = var.aks_subnet_id
  mode                        = "User"
  auto_scaling_enabled        = each.value.auto_scaling_enabled
  min_count                   = each.value.auto_scaling_enabled ? each.value.min_count : null
  max_count                   = each.value.auto_scaling_enabled ? each.value.max_count : null
  max_pods                    = each.value.max_pods
  zones                       = each.value.zones
  os_sku                      = each.value.pod_sandboxing ? "AzureLinux" : null
  workload_runtime            = each.value.pod_sandboxing ? "KataVmIsolation" : null
  temporary_name_for_rotation = "rot${substr(sha256(each.key), 0, 8)}"
  dynamic "kubelet_config" {
    for_each = each.value.pod_max_pid == null ? [] : [each.value.pod_max_pid]
    content {
      pod_max_pid = kubelet_config.value
    }
  }
}
