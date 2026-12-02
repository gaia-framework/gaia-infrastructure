mock_provider "azurerm" {}

variables {
  subscription_id     = "11111111-1111-1111-1111-111111111111"
  resource_group_name = "rg-computers-contract"
  location            = "centralus"
  gallery_name        = "computerscontract"
  vnet_cidr           = "10.60.0.0/16"
  guest_subnet_cidr   = "10.60.1.0/24"
  allocator           = { existing_principal_id = "22222222-2222-2222-2222-222222222222" }
}

run "external_allocator" {
  command = plan
  assert {
    condition     = length(module.allocator) == 0 && azurerm_role_assignment.allocator.principal_id == var.allocator.existing_principal_id
    error_message = "An enrolled credential must not create another allocator."
  }
  assert {
    condition     = length(azurerm_network_security_group.guests.security_rule) == 1 && alltrue([for rule in azurerm_network_security_group.guests.security_rule : rule.direction == "Inbound" && rule.access == "Deny" && rule.source_address_prefix == "*" && rule.destination_port_range == "*" && rule.destination_address_prefix == "*" && rule.protocol == "*"])
    error_message = "The guest subnet must deny inbound connections, including from peer Computers."
  }
  assert {
    condition     = alltrue([for p in azurerm_role_definition.allocator.permissions : alltrue([for action in p.actions : !strcontains(action, "*") && !endswith(lower(action), "/delete") && !startswith(action, "Microsoft.Authorization/")])])
    error_message = "The allocator must not have wildcard permissions, retirement authority or role management."
  }
}

run "aks_allocator" {
  command = plan
  variables {
    allocator = { federation = { issuer_url = "https://issuer.example.com/", namespace = "gaia", service_account = "gaia-computer-maintenance" } }
  }
  assert {
    condition     = length(module.allocator) == 1
    error_message = "The hosted AKS profile must create its dedicated allocator."
  }
}

run "ambiguous_allocator" {
  command = plan
  variables {
    allocator = {
      existing_principal_id = "22222222-2222-2222-2222-222222222222"
      federation            = { issuer_url = "https://issuer.example.com/", namespace = "gaia", service_account = "maintenance" }
    }
  }
  expect_failures = [var.allocator]
}
