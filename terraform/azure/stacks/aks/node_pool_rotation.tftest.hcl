mock_provider "azurerm" {}

run "zoned_user_pool_without_custom_kubelet" {
  command = plan
  module {
    source = "../../modules/aks"
  }
  variables {
    aks_cluster_name    = "gaia-test"
    location            = "eastus2"
    resource_group_name = "gaia-test"
    node_resource_group = "gaia-test-nodes"
    dns_prefix          = "gaia-test"
    node_vm_size        = "Standard_D2s_v5"
    node_count          = 1
    aks_subnet_id       = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-test/providers/Microsoft.Network/virtualNetworks/test/subnets/nodes"
    identity_id         = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/gaia-test/providers/Microsoft.ManagedIdentity/userAssignedIdentities/cluster"
    authorized_cidrs    = ["192.0.2.10/32"]
    user_node_pools = [{
      name                 = "regular"
      vm_size              = "Standard_D2s_v5"
      node_count           = 1
      os_disk_size_gb      = 64
      auto_scaling_enabled = false
      max_pods             = 30
      zones                = ["1"]
    }]
  }
  assert {
    condition     = azurerm_kubernetes_cluster_node_pool.user["regular"].temporary_name_for_rotation == "rot${substr(sha256("regular"), 0, 8)}"
    error_message = "A user pool must retain a rotation name when no custom PID configuration is present."
  }
}
