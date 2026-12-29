# An email address the organization's notifications can be sent to.
resource "clickhouse_notification_destination" "oncall" {
  email = "oncall@example.com"
}
