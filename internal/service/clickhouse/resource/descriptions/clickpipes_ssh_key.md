You can use the `clickhouse_clickpipes_ssh_key` resource to create a standalone, service-scoped SSH key resource for ClickPipes.

The server generates a keypair and returns the OpenSSH `public_key`. Set `key_type` to choose the algorithm: `ed25519` (the default), `ecdsa` (ECDSA on NIST P-256), `ecdsa-p384` (ECDSA on NIST P-384) or `mldsa44-ed25519` (a post-quantum composite of ML-DSA-44 and Ed25519). Bastions running in FIPS mode reject Ed25519 keys, so use one of the ECDSA types for them; `mldsa44-ed25519` keys contain an Ed25519 key too, so don't use them there either. `mldsa44-ed25519` keys need a bastion running OpenSSH 10.6 or later. Install that public key in your bastion's `authorized_keys` so that ClickPipes can tunnel through it. The private key never leaves ClickHouse Cloud.

Once created, reference the resource from a ClickPipe source via its `ssh_key_resource_id` attribute (supported on Kafka, Postgres, MySQL, and MongoDB sources) instead of providing inline SSH configuration. A reference is mutually exclusive with inline SSH config and is immutable on the pipe; changing it forces the pipe to be recreated.

The resource lifecycle is:

- `pending` — created, connectivity not yet validated.
- `active` — the last connectivity validation succeeded.
- `failed` — the last connectivity validation failed.

All attributes (`name`, `description`, `host`, `port`, `username`, `key_type`) are immutable; changing any of them forces resource replacement — the public API exposes no update operation for SSH key resources. A replacement generates a new keypair, so the new `public_key` must be installed on the bastion, and every ClickPipe that references the key through `ssh_key_resource_id` is replaced too. If `key_type` is omitted, the replacement generates an Ed25519 key whatever the previous type was, so set `key_type` explicitly to keep any other type.

`key_type` is read from `public_key`, so keys created before the attribute existed, and imported keys, report their actual type. Setting `key_type` to that type on an existing key does not replace it.

~> **Note:** Connectivity validation requires the public key to already be installed on the bastion, so it is a day-2 operation performed out of band and is not run automatically when the resource is created.
