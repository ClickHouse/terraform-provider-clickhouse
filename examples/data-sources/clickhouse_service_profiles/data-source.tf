# Step 1: discover the profiles available to your organization.
# Apply this alone first and inspect the output to pick a profile:
#
#   terraform output available_profiles
data "clickhouse_service_profiles" "byoc" {
  # With byoc_id set, region_id can be omitted: the BYOC infrastructure's
  # region is used. Setting it to the service's region checks that the two
  # match, which the service create requires. Without byoc_id, region_id is
  # required.
  byoc_id   = var.byoc_id # BYOC profiles are only returned when set
  region_id = var.byoc_region
}

output "available_profiles" {
  value = data.clickhouse_service_profiles.byoc.profiles
}

# Step 2: set profile to the chosen name. Selecting by list position
# (e.g. profiles[0].profile) can switch the service to a different profile
# if the API reorders the list.
resource "clickhouse_service" "byoc" {
  name           = "byoc-service"
  cloud_provider = "aws"
  region         = var.byoc_region # must be the BYOC infrastructure's region
  byoc_id        = var.byoc_id

  ip_access = [
    {
      source      = "192.168.2.63"
      description = "Test IP"
    }
  ]

  profile               = "v1-standard-byoc-4"
  min_replica_memory_gb = 8 # must equal the profile's memory_gi
  max_replica_memory_gb = 8

  password_hash = "n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=" # base64 encoded sha256 hash of "test"

  lifecycle {
    # Fail at plan time with a clear message if the pinned profile is no
    # longer available for this BYOC infra/region.
    precondition {
      condition     = contains([for p in data.clickhouse_service_profiles.byoc.profiles : p.profile], "v1-standard-byoc-4")
      error_message = "Profile v1-standard-byoc-4 is not available for this BYOC infra/region."
    }
    prevent_destroy = true
  }
}
