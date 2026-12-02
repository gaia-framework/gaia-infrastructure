# Supply a fresh cluster_name and private kubeconfig_path for the first run.
run "create_local_cluster" {
  command = apply
  module {
    source = "../../../terraform/local/stacks/kind"
  }
}

run "install_argocd" {
  command = apply
  module {
    source = "../../../terraform/kubernetes/stacks/argocd"
  }
  variables {
    context         = run.create_local_cluster.context
    kubeconfig_path = run.create_local_cluster.kubeconfig_path
  }
  assert {
    condition     = helm_release.argocd.status == "deployed"
    error_message = "The Argo CD release must finish deploying on the new cluster."
  }
}
