resource "clickhouse_clickpipes_ssh_key" "bastion" {
  service_id  = "3a10a385-ced2-452e-abb8-908c80976a8f"
  name        = "production-bastion"
  description = "Bastion for the prod VPC"
  host        = "bastion.example.com"
  port        = 22
  username    = "clickpipes"

  # Optional. Defaults to ed25519; use ecdsa (P-256) or ecdsa-p384 (P-384)
  # for bastions running in FIPS mode, or mldsa44-ed25519 (post-quantum) for
  # bastions running OpenSSH 10.6 or later. Set it explicitly: when omitted, a
  # replacement generates an ed25519 key.
  key_type = "ecdsa-p384"
}

# The server generates the keypair; install the returned public key on the
# bastion's authorized_keys so ClickPipes can tunnel through it.
output "bastion_public_key" {
  value = clickhouse_clickpipes_ssh_key.bastion.public_key
}

# Reference the SSH key resource from a ClickPipe source instead of inline SSH config.
resource "clickhouse_clickpipe" "postgres_via_bastion" {
  service_id = "3a10a385-ced2-452e-abb8-908c80976a8f"
  name       = "postgres-cdc"

  source = {
    postgres = {
      host                = "10.0.0.5"
      port                = 5432
      database            = "app"
      ssh_key_resource_id = clickhouse_clickpipes_ssh_key.bastion.id

      # ... remaining Postgres source configuration ...
    }
  }

  # ... destination, scaling, etc. ...
}
