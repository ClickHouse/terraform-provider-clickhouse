resource "clickhouse_notification_destination" "oncall" {
  email = "oncall@example.com"
}

# What the email address receives.
resource "clickhouse_notification_routing" "oncall" {
  destination_id = clickhouse_notification_destination.oncall.id

  rules = [
    {
      effect        = "enabled"
      notifications = ["service_backup_failed", "service_metrics_too_many_parts"]
      resources     = [clickhouse_service.prod.id]
    },
    {
      # Billing notifications are about the organization, so they take its ID.
      effect        = "disabled"
      notifications = ["billing_payment_method_updated"]
      resources     = [var.organization_id]
    },
  ]
}

# What a Slack channel connected in the console receives.
data "clickhouse_notification_slack_channel" "alerts" {
  name = "#cloud-alerts"
}

resource "clickhouse_notification_routing" "alerts" {
  destination_id = data.clickhouse_notification_slack_channel.alerts.id

  rules = [
    {
      effect        = "enabled"
      notifications = ["service_backup_failed"]
      # No wildcards: a for expression covers the services the configuration declares.
      resources = [for service in clickhouse_service.fleet : service.id]
    },
  ]
}
