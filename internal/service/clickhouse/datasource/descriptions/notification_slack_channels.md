~> **Note:** This data source is in beta.

Every Slack channel connected to the organization, so a configuration can discover what is available or
build routing over several at once.

Slack channels are connected in the ClickHouse console, because installing the Slack app needs a person to
approve it in Slack. Custom email destinations are not listed here; those are
`clickhouse_notification_destination` resources.

`workspace` narrows the result to the channels of one Slack workspace.
