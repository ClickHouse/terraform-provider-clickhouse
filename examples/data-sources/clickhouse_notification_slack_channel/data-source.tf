# A Slack channel is connected in the ClickHouse console; this references one by name.
data "clickhouse_notification_slack_channel" "alerts" {
  name = "#cloud-alerts"
}

# Give the workspace when two connected Slack workspaces both hold a channel of this name.
data "clickhouse_notification_slack_channel" "acme_alerts" {
  name      = "#cloud-alerts"
  workspace = "acme"
}
