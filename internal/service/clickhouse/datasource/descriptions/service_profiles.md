List the custom instance profiles available to the organization in a given
region, e.g. dynamic BYOC profiles like `v1-standard-byoc-4`, or the Gen 2
hardware profile `v2-default`.

With `byoc_id`, the list holds the profiles configured for that BYOC
infrastructure and never `v2-default`. Without `byoc_id`, `v2-default` is
listed in AWS regions where Gen 2 is available, for organizations enabled for
Gen 2 on a SCALE or ENTERPRISE plan (or through a per-organization override).
In a region that offers only Gen 2 hardware, the list holds only `v2-default`,
or is empty if Gen 2 isn't available to the organization there. A listed
`v2-default` doesn't guarantee a create succeeds: the API checks the
organization's eligibility when you apply (see the `profile` attribute of the
`clickhouse_service` resource).

Pass `byoc_id` to include the profiles configured for that BYOC infrastructure — BYOC
profiles are only returned when it is set, and `region_id` can then be
omitted (the BYOC infrastructure's region is used; if both are set they must
match). Without `byoc_id`, `region_id` is required. The `profile` value can
be passed to the `profile` attribute of the `clickhouse_service` resource.
Returns an empty list when no profile matches the infrastructure, region and
organization rules above.
Read-only.
