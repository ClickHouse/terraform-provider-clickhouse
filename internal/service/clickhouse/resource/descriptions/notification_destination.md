~> **Note:** This resource is in beta.

Email address an organization's notifications can be sent to, in addition to its members' own addresses.

Use `clickhouse_notification_routing` to choose what this address receives; a destination on its own
receives whatever the organization's defaults send it.

Only an email address can be created here. A Slack channel is connected in the ClickHouse console,
because installing the Slack app needs a person to approve it in Slack; reference one with the
`clickhouse_notification_slack_channel` data source.

Adding an address the organization already holds adopts the existing destination rather than creating a
second one, so two configurations naming the same address describe the same thing. Destroying this
resource removes the address and the routing that pointed at it, including routing written elsewhere.
