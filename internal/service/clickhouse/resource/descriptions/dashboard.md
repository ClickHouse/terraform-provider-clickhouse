Use this resource to manage a SQL Console dashboard for a ClickHouse Cloud service.

~> **Note:** This resource is in beta. Its behavior may change in future provider versions.

Users with `control-plane:service:manage` can edit, delete, or share Terraform-managed dashboards in the SQL Console UI, which displays an overwrite warning banner. The next `terraform apply` overwrites manual UI edits. Users with only `control-plane:service:view` have view-only access.

Define panels, filters, and settings in `config_json`, and reference `clickhouse_saved_query` resources by `id` inside panel definitions. You can import an existing service-owned dashboard using `service_id:dashboard_id`.
