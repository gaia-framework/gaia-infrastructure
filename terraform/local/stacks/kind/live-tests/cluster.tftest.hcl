run "ready_cluster" {
  command = apply

  assert {
    condition     = kind_cluster.gaia.name == var.cluster_name && length(kind_cluster.gaia.endpoint) > 0
    error_message = "Expected the requested kind cluster and a Kubernetes API endpoint."
  }
}
