variable "organization_id" {
  type = string
}

variable "token_key" {
  type      = string
  sensitive = true
}

variable "token_secret" {
  type      = string
  sensitive = true
}

variable "service_name" {
  type    = string
  default = "My Named Warehouse"
}

variable "region" {
  type    = string
  default = "us-east-2"
}

locals {
  # Warehouse names must be unique in the organization, 1 to 50 characters, letters, digits and spaces only.
  warehouse_name = trimspace(substr(replace(var.service_name, "/[^A-Za-z0-9 ]/", " "), 0, 50))
}

resource "clickhouse_service" "primary" {
  name                 = var.service_name
  warehouse_name       = local.warehouse_name
  cloud_provider       = "aws"
  region               = var.region
  idle_scaling         = true
  idle_timeout_minutes = 5
  password_hash        = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"

  ip_access = [
    {
      source      = "0.0.0.0"
      description = "Anywhere"
    }
  ]

  min_replica_memory_gb = 8
  max_replica_memory_gb = 120
}

output "service_id" {
  value = clickhouse_service.primary.id
}

output "warehouse_id" {
  value = clickhouse_service.primary.warehouse_id
}

output "warehouse_name" {
  value = clickhouse_service.primary.warehouse_name
}
