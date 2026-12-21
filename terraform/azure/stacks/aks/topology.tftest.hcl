mock_provider "azurerm" {}
mock_provider "azapi" {}

override_module {
  target = module.aks
  outputs = {
    kubelet_object_id      = "22222222-2222-2222-2222-222222222222"
    oidc_issuer_url        = "https://issuer.example.com/"
    node_resource_group_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-nodes"
  }
}
variables {
  subscription_id = "11111111-1111-1111-1111-111111111111"
  suffix          = "example1234"
  operator_ip     = "192.0.2.10"
}
run "standard_aks" {
  command = plan
  assert {
    condition     = length(local.workspace_pools) == 0 && var.network_policy == null
    error_message = "Ordinary AKS must keep its existing pool and network policy defaults."
  }
  assert {
    condition     = length(module.argocd_registry_reader) == 0 && length(azurerm_role_assignment.argocd_pull) == 0
    error_message = "Ordinary AKS must not grant an Argo registry identity."
  }
  assert {
    condition     = length(module.byo) == 0 && length(azurerm_role_assignment.controller) == 0 && length(module.network.subnet_ids) == 1
    error_message = "Ordinary AKS should only create the node subnet."
  }
}
run "new_private_registry_with_gateways" {
  command = plan
  variables {
    registry               = { private_access = true, endpoint_subnet_cidr = "10.41.7.0/27" }
    gateway_modes          = ["byo", "managed"]
    argocd_registry_reader = { identity_name = "charts" }
  }
  assert {
    condition = (
      length(module.network.subnet_ids) == 4 && contains(keys(module.network.subnet_ids), "registry") &&
      azurerm_role_assignment.pull.role_definition_name == "AcrPull" &&
      azurerm_role_assignment.argocd_pull[0].role_definition_name == "AcrPull"
    )
    error_message = "Private access must add its own endpoint subnet and keep separate kubelet and Argo pull grants."
  }
}

run "existing_private_registry" {
  command = plan
  variables {
    registry = {
      existing_id    = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/registry/providers/Microsoft.ContainerRegistry/registries/sharedcharts"
      private_access = true
    }
    argocd_registry_reader = { identity_name = "charts" }
  }
  override_data {
    target = module.images.data.azapi_resource.existing
    values = {
      output = {
        sku = { name = "Premium" }
        properties = {
          loginServer         = "sharedcharts.azurecr.io"
          publicNetworkAccess = "Disabled"
          roleAssignmentMode  = "AbacRepositoryPermissions"
        }
      }
    }
  }
  assert {
    condition = (
      azurerm_role_assignment.pull.role_definition_name == "Container Registry Repository Reader" &&
      azurerm_role_assignment.argocd_pull[0].role_definition_name == "Container Registry Repository Reader" &&
      contains(keys(module.network.subnet_ids), "registry") &&
      azurerm_role_assignment.pull.scope == var.registry.existing_id &&
      azurerm_role_assignment.argocd_pull[0].scope == var.registry.existing_id
    )
    error_message = "Both Azure identities need a pull grant on the selected external registry."
  }
}

run "reject_registry_in_node_group" {
  command = plan
  variables {
    names    = { nodes_rg = "example-nodes" }
    registry = { existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/EXAMPLE-NODES/providers/Microsoft.ContainerRegistry/registries/sharedcharts" }
  }
  override_data {
    target = module.images.data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedcharts.azurecr.io", publicNetworkAccess = "Enabled", roleAssignmentMode = "LegacyRegistryPermissions" } } }
  }
  expect_failures = [azurerm_resource_group.test]
}

run "same_node_group_name_in_another_subscription" {
  command = plan
  variables {
    names    = { nodes_rg = "example-nodes" }
    registry = { existing_id = "/subscriptions/22222222-2222-2222-2222-222222222222/resourceGroups/EXAMPLE-NODES/providers/Microsoft.ContainerRegistry/registries/sharedcharts" }
  }
  override_data {
    target = module.images.data.azapi_resource.existing
    values = { output = { properties = { loginServer = "sharedcharts.azurecr.io", publicNetworkAccess = "Enabled", roleAssignmentMode = "LegacyRegistryPermissions" } } }
  }
  assert {
    condition     = azurerm_role_assignment.pull.scope == var.registry.existing_id
    error_message = "Only the AKS subscription's node group belongs to this cluster."
  }
}

run "invalid_registry_subnet" {
  command = plan
  variables {
    registry = { private_access = true, endpoint_subnet_cidr = "invalid" }
  }
  expect_failures = [var.registry]
}

run "registry_subnet_too_small" {
  command = plan
  variables {
    registry = { private_access = true, endpoint_subnet_cidr = "10.41.6.0/30" }
  }
  expect_failures = [var.registry]
}

run "workspace_pool_requires_network_policy" {
  command = plan
  variables {
    workspace_node_pool = { vm_size = "Standard_D2s_v5" }
  }
  expect_failures = [azurerm_resource_group.test]
}
run "workspace_pool" {
  command = plan
  variables {
    workspace_node_pool = { vm_size = "Standard_D2s_v5", zones = ["1"] }
    network_policy      = "calico"
  }
  assert {
    condition = (
      length(local.workspace_pools) == 1 && local.workspace_pools[0].pod_max_pid == 512
      && local.workspace_pools[0].name == "workspaces" && local.workspace_pools[0].node_count == 1
      && !local.workspace_pools[0].auto_scaling_enabled && contains(local.workspace_pools[0].zones, "1")
      && !local.workspace_pools[0].pod_sandboxing
    )
    error_message = "The explicit workspace option should allocate a bounded user pool in the selected zone."
  }
}
run "opt_in_workspace_pod_sandbox" {
  command = plan
  variables {
    workspace_node_pool = { vm_size = "Standard_D4ads_v6", pod_sandboxing = true, zones = ["1"] }
    network_policy      = "calico"
  }
  assert {
    condition     = local.workspace_pools[0].pod_sandboxing && local.workspace_pools[0].pod_max_pid == 512
    error_message = "The isolated workspace pool must carry its explicit runtime choice and process ceiling."
  }
}
run "unbounded_workspace_pids" {
  command = plan
  variables {
    workspace_node_pool = { vm_size = "Standard_D2s_v5", pod_max_pid = -1 }
    network_policy      = "calico"
  }
  expect_failures = [var.workspace_node_pool]
}
run "federated_chart_reader" {
  command = plan
  variables {
    argocd_registry_reader = { identity_name = "charts", namespace = "platform", service_account = "chart-reader" }
  }
  assert {
    condition     = length(module.argocd_registry_reader) == 1 && azurerm_role_assignment.argocd_pull[0].role_definition_name == "AcrPull"
    error_message = "An explicitly configured repo-server needs a registry reader."
  }
}
run "managed_gateway" {
  command = plan
  variables { gateway_modes = ["managed"] }
  assert {
    condition     = length(module.byo) == 0 && contains(keys(module.network.subnet_ids), "managed") && length(azurerm_federated_identity_credential.controller) == 1
    error_message = "The managed controller needs a delegated subnet and workload identity."
  }
}
run "both_gateways" {
  command = plan
  variables { gateway_modes = ["managed", "byo"] }
  assert {
    condition     = length(module.byo) == 1 && length(module.network.subnet_ids) == 3
    error_message = "Each gateway needs its own subnet."
  }
}

run "platform_features_off_by_default" {
  command = plan
  assert {
    condition     = !var.enable_secrets_store_csi && length(module.vault_reader) == 0 && length(module.csi_reader) == 0 && length(module.gateway_waf) == 0
    error_message = "A standard cluster must not acquire vault permissions or a billable WAF."
  }
}
run "managed_gateway_with_vault_and_waf" {
  command = plan
  variables {
    gateway_modes            = ["managed"]
    enable_secrets_store_csi = true
    gateway_waf              = { name = "example-waf" }
    vault_reader = {
      name             = "example-reader"
      vault_id         = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example/providers/Microsoft.KeyVault/vaults/example"
      service_accounts = { eso = { name = "gaia-eso-reader", namespace = "custom" } }
    }
  }
  assert {
    condition     = length(module.byo) == 0 && length(module.gateway_waf) == 1 && length(azurerm_role_assignment.vault_reader) == 1 && length(azurerm_role_assignment.waf_controller) == 1
    error_message = "A managed gateway uses the controller with scoped access."
  }
}

run "csi_secret_boundary" {
  command = plan
  variables {
    csi_reader = {
      name            = "csi-reader"
      namespace       = "gaia"
      service_account = "gaia-csi-reader"
      secret_id       = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example/providers/Microsoft.KeyVault/vaults/example/secrets/gaia-runtime"
    }
  }
  assert {
    condition     = azurerm_role_assignment.csi_reader[0].scope == var.csi_reader.secret_id && length(azurerm_role_assignment.vault_reader) == 0
    error_message = "The CSI reader must only be granted the selected secret."
  }
}
