~> **Note:** This resource is in beta and its behavior may change in future provider versions.

Manages a JWT authentication provider of a [ClickHouse Cloud Managed Postgres](https://clickhouse.com/cloud/postgres)
service. Database roles that are members of `chpg_jwt` log in with a JSON Web Token from the provider instead of
a password.

Postgres verifies each token's signature against the provider's JSON Web Key Set (JWKS) and checks its `iss` and
`aud` claims. Without `subjects`, the token subject (`sub` claim) must be the name of the role. With `subjects`,
each listed subject logs in as the role it maps to, and any other subject is denied.

## Requirements

- JWT providers must be enabled for the organization, and the API key needs permission to view the Postgres
  service to read a provider and to manage it for any change. Creating and updating a provider also require a plan
  that includes JWT providers; reading and deleting do not. Otherwise the API returns `403 FORBIDDEN`.
- `jwks_url` must be a public `https://` URL that serves at least one RS256, ES256 or ES384 signing key. ClickHouse
  Cloud fetches it when the provider is created and when `jwks_url` changes, so the apply fails if the URL is
  unreachable.
- A role can only log in with a token once it is a member of `chpg_jwt`. Enroll it as a superuser with
  `GRANT chpg_jwt TO <role>`. This resource does not create roles or grant membership, and it does not check that
  the roles in `subjects` exist.
- A Postgres service can have at most 5 JWT providers, and only one per `issuer` and `audience` pair.
- Read replicas inherit the JWT providers of their primary and reject changes. Use the ID of the primary for
  `postgres_id` and for import.
- Services managed by the Vercel integration cannot have their JWT providers changed.

A change can take a moment to reach the Postgres service after the apply finishes.

## Supported lifecycle

- Create
- Read
- Update `audience`, `jwks_url` and `subjects` in place. Changing `postgres_id` or `issuer` replaces the provider.
  Terraform deletes the old provider before creating the new one, so tokens are rejected in between. Add
  `lifecycle { create_before_destroy = true }` to create the new one first.
- Delete. Tokens from the provider are no longer accepted.
- Import by `<postgres_id>:<id>`
