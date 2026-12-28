You can use the *clickhouse_service_scheduled_scaling* resource to manage time-based scaling rules for a ClickHouse Cloud service.

A schedule is a set of recurring weekly windows. The server rejects any pair of entries that overlap in time, so at most one window is active at any moment. While a window is active the service uses the replica count, memory bounds, and idle-scaling settings declared on that entry; otherwise the service falls back to its base auto-scaling configuration.

~> **Note:** This resource is in beta. Scheduled scaling must be enabled for your organization (`canUseScheduledAutoscaling`). Reach out to ClickHouse support if the API returns `403 FORBIDDEN`. Each entry is vertical by default — a fixed replica count (`min_replicas == max_replicas`); set `autoscaling_mode = "horizontal"` to scale the replica count across a `min_replicas`–`max_replicas` band at fixed per-replica memory. A schedule allows a maximum of 10 entries.

## Gen 2 services

A Gen 2 service (`profile = "v2-default"` on `clickhouse_service`) uses a fixed size and can't idle, and so does every schedule entry on it:

- `min_replica_memory_gb` must equal `max_replica_memory_gb`.
- The replica count is fixed: `min_replicas` must equal `max_replicas`.
- `idle_scaling` can't be `true`.

This resource can't see the service's profile, so these rules are checked by the API when the schedule is applied, and a rejected entry fails the apply with the API's error message.

## Switching a service between Gen 1 and Gen 2

A service with a schedule can't switch between Gen 1 and Gen 2 hardware (changing `profile` on `clickhouse_service` to or from `v2-default`): the apply fails with the API's error asking you to delete the schedule first. To switch a service that has a schedule:

1. Remove the `clickhouse_service_scheduled_scaling` resource and change `profile` on `clickhouse_service` in the same apply. When the schedule's `service_id` references the service resource (`service_id = clickhouse_service.<name>.id`), Terraform deletes the schedule before it updates the service.
2. In a later apply, add a `clickhouse_service_scheduled_scaling` resource with entries for the new hardware.

When the schedule doesn't depend on the service resource (for example, `service_id` is a fixed ID or a variable that isn't set from `clickhouse_service.<name>.id`), Terraform has no order to follow and may update the service first. In that case, remove the schedule in one apply and change `profile` in the next.

If the API refuses the switch for another reason (for example, the organization isn't enabled for Gen 2), the schedule has already been deleted in that apply. Add it back, or fix the cause and apply the profile change again.

## Hour ranges

Hour ranges are asymmetric:

- `start_hour_utc` accepts `0`–`23`.
- `end_hour_utc` accepts `1`–`24`.
- `start_hour_utc` and `end_hour_utc` must differ.
- Set `start_hour_utc = 0` and `end_hour_utc = 24` for a 24-hour window.
- Set `end_hour_utc < start_hour_utc` to wrap overnight (e.g. `22` to `6` covers 22:00–06:00 next day).
