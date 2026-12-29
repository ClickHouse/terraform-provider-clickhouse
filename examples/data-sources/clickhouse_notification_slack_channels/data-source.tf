# Every Slack channel connected to the organization.
data "clickhouse_notification_slack_channels" "all" {}

# Only the channels of one Slack workspace.
data "clickhouse_notification_slack_channels" "acme" {
  workspace = "acme"
}
