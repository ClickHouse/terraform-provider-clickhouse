~> **Note:** This resource is in beta.

What one notification destination receives: a set of rules over notification types and the resources they
are about.

This resource owns **all** routing for its `destination_id`, the same way `clickhouse_role_assignment`
owns a role's assignments. Two of these for one destination overwrite each other.

Only the rules declared here are reconciled. Routing added elsewhere, in the console or by another tool,
is left alone and is not reported as drift — so this resource describes what it was given, not everything
the destination receives. A rule whose stored routing no longer matches is re-applied on the next plan.

`effect` mirrors the API: `enabled` and `disabled` store an explicit choice, and `inherit` removes the
stored choice so the notification follows the organization's default again, whoever made it. `inherit` is
therefore how a configuration asserts "this follows the default" over something changed in the console.

There are no wildcards. A rule covers the resource IDs it names and nothing created afterwards; use a
`for` expression over the resources the configuration already declares.
