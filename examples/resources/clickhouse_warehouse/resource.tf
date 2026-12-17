resource "clickhouse_service" "primary" {
  ...
}

resource "clickhouse_warehouse" "main" {
  id   = clickhouse_service.primary.warehouse_id
  name = "analytics"
}

resource "clickhouse_service" "secondary" {
  warehouse_id = clickhouse_warehouse.main.id
  ...
}
