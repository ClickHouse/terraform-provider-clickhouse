variable "service_id" {
  description = "ID of an existing ClickHouse Cloud service."
  type        = string
}

resource "clickhouse_saved_query" "total_rows" {
  service_id = var.service_id

  name     = "Total rows"
  sql      = "SELECT count() AS total FROM system.tables"
  database = "default"
}

resource "clickhouse_dashboard" "example" {
  service_id = var.service_id
  name       = "Service overview"

  config_json = jsonencode({
    dashboardObjects = {
      total_rows = {
        id = "total_rows"
        config = {
          type      = "bigStat"
          elementId = "total_rows"
          queryId   = clickhouse_saved_query.total_rows.id
          title     = "Total tables"
        }
      }
    }
    dashboardObjectPositions = {
      total_rows = {
        x = 0
        y = 0
        w = 6
        h = 4
      }
    }
    settings = {
      rowLimit = 100
    }
  })
}
