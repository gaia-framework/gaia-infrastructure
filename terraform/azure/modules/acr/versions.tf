terraform {
  required_providers {
    azapi   = { source = "Azure/azapi", version = ">= 2.4, < 3" }
    azurerm = { source = "hashicorp/azurerm", version = ">= 4.81, < 5" }
  }
}
