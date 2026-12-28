~> **Note:** This data source is in beta.

One Slack channel connected to the organization, looked up by name, so a `clickhouse_notification_routing`
resource can name it.

A Slack channel is connected in the ClickHouse console, because installing the Slack app needs a person to
approve it in Slack. There is no resource for one; this data source references what is already connected.

A channel name is unique inside one Slack workspace, not across an organization, so give `workspace` when
two connected workspaces both hold a channel of this name. The lookup fails, naming the candidates, rather
than picking one.
