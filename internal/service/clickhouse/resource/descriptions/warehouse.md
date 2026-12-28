~> **Note:** This resource is in beta.

You can use the *clickhouse_warehouse* resource to name a ClickHouse Cloud warehouse.

A warehouse is a group of services that share the same data. ClickHouse Cloud creates it together with its primary service, so this resource does not create or delete warehouses. It adopts the warehouse of an existing service and sets its name:

- Set `warehouse_id` to the `warehouse_id` attribute of the primary `clickhouse_service`.
- Attach secondary services with `warehouse_id = clickhouse_warehouse.<name>.id`.

Destroying the resource only removes it from the Terraform state. The warehouse keeps its name and goes away when its last service is deleted.

## Limits

- Until this resource is applied, the warehouse has the default name `<service name> warehouse`. You can't set the name when the primary service is created.
- Names are 1–50 characters: ASCII letters (A–Z, a–z), digits (0–9), spaces and `- _ / . ( ) [ ] '`, not starting or ending with a space. They must be unique in the organization, case-insensitive.
- A duplicate name fails the apply after the service is already created. The service stays in the state, but the `clickhouse_warehouse` resource is not saved, so the next apply creates it again and retries the rename.
- Pointing `warehouse_id` at another warehouse doesn't free the name on the old one, so keeping the same `name` fails as a duplicate. The same happens when a primary service is replaced with `create_before_destroy`. Rename the old warehouse first.
- Manage each warehouse from one `clickhouse_warehouse` resource. Two resources with the same `warehouse_id` overwrite each other's name on every apply.
- Renaming needs the `control-plane:service:manage` permission on the warehouse's primary service.
- ClickStack warehouses can't be renamed.
