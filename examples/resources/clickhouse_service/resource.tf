resource "clickhouse_service" "service" {
  name           = "My Service"
  cloud_provider = "aws"
  region         = "us-east-1"
  idle_scaling   = true

  ip_access = [
    {
      source      = "192.168.2.63"
      description = "Test IP"
    }
  ]

  tags = {
    Environment = "Staging",
  }

  min_total_memory_gb  = 24
  max_total_memory_gb  = 360
  idle_timeout_minutes = 5

  password_hash = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"
}

# Horizontal autoscaling: the replica count scales between min_replicas and max_replicas at a fixed
# per-replica memory (min_replica_memory_gb == max_replica_memory_gb). Requires horizontal autoscaling
# to be enabled for your organization. num_replicas is forbidden in horizontal mode.
resource "clickhouse_service" "horizontal_service" {
  name           = "My Horizontally-Scaling Service"
  cloud_provider = "aws"
  region         = "us-east-1"
  idle_scaling   = true

  ip_access = [
    {
      source      = "192.168.2.63"
      description = "Test IP"
    }
  ]

  autoscaling_mode      = "horizontal"
  min_replicas          = 3
  max_replicas          = 10
  min_replica_memory_gb = 16
  max_replica_memory_gb = 16

  idle_timeout_minutes = 5

  password_hash = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"
}

# Restore a backup stored in your own bucket into a new service. backup_encryption_config is the
# encryption_config.json from that bucket. It is write-only (Terraform >= 1.11), and the restored
# service always has TDE enabled, so transparent_data_encryption.enabled must be true. backup_id cannot
# be changed on an existing service: to restore a different backup, destroy the service and create a new one.
resource "clickhouse_service" "restored_service" {
  name           = "My Restored Service"
  cloud_provider = "aws"
  region         = "us-east-1" # must match the region of the backup's source service

  ip_access = [
    {
      source      = "192.168.2.63"
      description = "Test IP"
    }
  ]

  min_replica_memory_gb = 16
  max_replica_memory_gb = 64

  backup_id                = "00000000-0000-0000-0000-000000000000"
  backup_encryption_config = file("${path.module}/encryption_config.json")

  transparent_data_encryption = {
    enabled = true
  }

  password_hash = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"
}

# Gen 2 hardware: profile = "v2-default". Requires an AWS region where Gen 2 is available and, except for a
# new service in a Gen 2-only region (see the profile attribute), an organization enabled for Gen 2. Gen 2
# services use a fixed size (min_replica_memory_gb == max_replica_memory_gb, a fixed replica count) and can't
# idle. Changing profile between "v1-default" and "v2-default" switches an existing service between Gen 1
# and Gen 2 in place. The API checks a switch at apply, and a switch in either direction needs the
# organization to be enabled for Gen 2 at the time of the switch (also for a service created in a Gen 2-only
# region without that opt-in). Set profile = "v1-default" to switch back to Gen 1 where the region offers it
# (removing profile keeps the service on Gen 2). A switch to Gen 2 must set a fixed size and
# idle_scaling = false in the same change when the service has a memory range, a replica range or idling.
# Changing only profile keeps the current size and idling, so after a switch to Gen 1 set a memory range
# (vertical scaling), a replica range (horizontal scaling, where available; replace num_replicas with
# min_replicas and max_replicas) or idling (idle_scaling = true with idle_timeout_minutes) in the same change
# or a later one. A BYOC service can't move to Gen 2, and a service on another custom profile can't switch
# (ask ClickHouse support to move it). A service with a clickhouse_service_scheduled_scaling resource must
# have that resource removed first: in the same apply when its service_id references this resource's id,
# otherwise in an earlier apply. Add a schedule for the new hardware in a later apply (the
# clickhouse_service_scheduled_scaling documentation explains the steps).
resource "clickhouse_service" "gen2_service" {
  name           = "My Gen 2 Service"
  cloud_provider = "aws"
  # Illustrative: use an AWS region where Gen 2 is available to your organization.
  region       = "us-east-1"
  profile      = "v2-default"
  idle_scaling = false

  ip_access = [
    {
      source      = "192.168.2.63"
      description = "Test IP"
    }
  ]

  num_replicas          = 3
  min_replica_memory_gb = 16
  max_replica_memory_gb = 16

  password_hash = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"
}
