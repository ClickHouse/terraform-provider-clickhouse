You can use the *clickhouse_clickpipe* resource to create and manage ClickPipes data ingestion pipelines in ClickHouse Cloud.

Supported source types: Kafka (Confluent, MSK, Azure Event Hubs, Redpanda, WarpStream), Object Storage (S3, GCS, Azure Blob), Kinesis, Postgres CDC, MySQL CDC, BigQuery, and MongoDB CDC.

Known limitations:

- ClickPipe does not support table updates for managed tables. If you need to update the table schema, you will have to do that externally.
- Changing the source type of an existing ClickPipe will force replacement (destroy and recreate).

Table resync (Postgres, MySQL, MongoDB and BigQuery CDC pipes):

- Changing a table mapping's `resync_version`, e.g. incrementing it, resyncs that table: it is copied again from the source with the mapping's current settings, then replaces its current destination table. Replication of the other tables is paused until the resync completes; track its progress in the ClickHouse Cloud console.
- Changing any other attribute of an existing mapping, except `target_table`, requires changing its `resync_version` in the same apply. `target_table` cannot be changed: remove the mapping and add a new one.
- A resync cannot be planned while the pipe stays `stopped`: the API resumes the pipe to resync the table, and it cannot be stopped again until the resync completes. Set `stopped = false` in the same apply, or resync after resuming the pipe.
- Setting `resync_version` for the first time resyncs nothing: on a new mapping, on an existing one, or after `terraform import`, it only records the version that later changes are compared against. Removing it resyncs nothing either.
- MongoDB structured ingestion: a resynced collection keeps its current columns, unless `structured_ingestion.reinfer_columns_on_resync` is `true`, which infers them again. A resync that changes `structured_ingestion.excluded_columns` requires `columns` or `reinfer_columns_on_resync`, as the current columns no longer match. `reinfer_columns_on_resync` can be changed without a resync. A resync of the whole pipe always keeps the current columns.

BigQuery CDC pipes:

- Tables can be added, removed and resynced, and `sync_interval_seconds`, `sync_cron`, `query_cdc_pull_sync_parallelism`, `sync_delay_seconds` and `pull_window_size_seconds` changed, without replacing the pipe. The provider pauses the pipe for the edit, and the API resumes it.
- Setting `sync_cron` switches syncs to the cron schedule, and `sync_interval_seconds` reads as null. Removing it switches back to `sync_interval_seconds`, or to its default of 60 when unset.
- Changing any other setting, `authentication` or `project_id` replaces the pipe, as does any `table_mappings` change in `snapshot` replication mode. `snapshot_staging_path` and `credentials` cannot be changed.
