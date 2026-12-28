resource "clickhouse_service" "primary" {
  ...

  # The server turns idling off on a primary once a secondary service joins its
  # warehouse. Set it off here too, or every plan shows a diff.
  idle_scaling = false
}

resource "clickhouse_warehouse" "main" {
  warehouse_id = clickhouse_service.primary.warehouse_id
  name         = "analytics"
}

resource "clickhouse_service" "secondary" {
  warehouse_id = clickhouse_warehouse.main.id
  ...
}
