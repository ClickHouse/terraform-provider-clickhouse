variable "postgres_id" {
  description = "ID of the primary Postgres service."
  type        = string
}

resource "clickhouse_postgres_jwt_provider" "example" {
  postgres_id = var.postgres_id

  issuer   = "https://auth.example.com"
  audience = var.postgres_id
  jwks_url = "https://auth.example.com/.well-known/jwks.json"

  # Each role must be a member of chpg_jwt: GRANT chpg_jwt TO app_role
  subjects = {
    "service-account-1" = "app_role"
  }
}
