variable "name" { type = string }
variable "resource_group_name" { type = string }
variable "location" { type = string }
variable "managed_rule_type" {
  default = "Microsoft_DefaultRuleSet"
}
variable "managed_rule_version" {
  default = "2.1"
}
variable "custom_rules" {
  type    = list(any)
  default = []
}
variable "waf_policy_enabled" {
  description = "Whether the WAF policy is enabled"
  type        = bool
  default     = true
}

variable "waf_policy_mode" {
  description = "WAF policy mode: Detection or Prevention"
  type        = string
  default     = "Prevention"
}

variable "gateway" {
  type    = object({ name = string, id = string })
  default = null
}
variable "tags" {
  type    = map(string)
  default = {}
}
