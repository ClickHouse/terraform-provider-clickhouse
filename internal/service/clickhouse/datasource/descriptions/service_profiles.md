List the custom instance profiles available to the organization in a given
region, e.g. dynamic BYOC profiles like `v1-standard-byoc-4`, or the Gen 2
hardware profile `v2-default`.

A non-empty `byoc_id` of a standard-access BYOC infrastructure (restricted-access
infrastructure isn't supported) selects that infrastructure's profiles in every region,
Gen 2-only regions included, and never lists `v2-default`; the organization's
custom hardware profiles entitlement and its allowed special profiles still
filter that list, so it can be empty. Without `byoc_id`, outside Gen 2-only regions,
`v2-default` is listed only for organizations enabled for Gen 2 on a SCALE or
ENTERPRISE plan (or through a per-organization override), in AWS regions where
Gen 2 is available. Without `byoc_id`, in a region that offers only Gen 2
hardware, the list holds only `v2-default`, or is empty when Gen 2 isn't
available to the organization there; the organization opt-in and the SCALE or
ENTERPRISE plan requirement don't apply, but an organization on the BYOC
organization tier, or whose settings block Gen 2, gets an empty list. A listed
`v2-default` doesn't show that a region is Gen 2-only, and doesn't guarantee a
create succeeds: for example, an organization on the BASIC organization tier
can see it in a Gen 2-only region, where the API refuses its creates (see the
`profile` attribute of the `clickhouse_service` resource).

Pass `byoc_id` to include the profiles configured for that BYOC infrastructure — BYOC
profiles are only returned when it is set, and `region_id` can then be
omitted (the BYOC infrastructure's region is used; if both are set they must
match). Without `byoc_id`, `region_id` is required. The `profile` value can
be passed to the `profile` attribute of the `clickhouse_service` resource.
Returns an empty list when no profile matches the infrastructure, region and
organization rules above.
Read-only.
