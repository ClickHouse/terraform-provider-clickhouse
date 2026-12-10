Use this resource to manage a SQL Console dashboard for a ClickHouse Cloud service. Service-owned dashboards appear read-only in the SQL Console UI.

~> **Note:** This resource is in beta. Its behavior may change in future provider versions.

Reference `clickhouse_saved_query` resources by `id` inside `config_json` panel definitions. You can import an existing service-owned dashboard using `service_id:dashboard_id`.
