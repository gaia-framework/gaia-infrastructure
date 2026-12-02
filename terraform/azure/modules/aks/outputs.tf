output "node_resource_group_id" { value = azurerm_kubernetes_cluster.this.node_resource_group_id }
output "oidc_issuer_url" { value = azurerm_kubernetes_cluster.this.oidc_issuer_url }
output "kubelet_object_id" { value = one(azurerm_kubernetes_cluster.this.kubelet_identity[*].object_id) }
