moved {
  from = azurerm_virtual_network.cluster
  to   = module.network.azurerm_virtual_network.this
}

moved {
  from = azurerm_subnet.nodes
  to   = module.network.azurerm_subnet.this["nodes"]
}

moved {
  from = azurerm_subnet.gateway["byo"]
  to   = module.network.azurerm_subnet.this["byo"]
}

moved {
  from = azurerm_subnet.gateway["managed"]
  to   = module.network.azurerm_subnet.this["managed"]
}

moved {
  from = azurerm_user_assigned_identity.cluster
  to   = module.cluster_identity.azurerm_user_assigned_identity.this
}
