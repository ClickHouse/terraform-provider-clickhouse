package clickhouse_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccWarehouseResource creates a primary service, names its warehouse, renames it and imports it.
// It runs only when CLICKHOUSE_TEST_WAREHOUSE_REGION names an AWS region to create the service in.
func TestAccWarehouseResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}
	region := os.Getenv("CLICKHOUSE_TEST_WAREHOUSE_REGION")
	if region == "" {
		t.Skip("warehouse acceptance test skipped unless env 'CLICKHOUSE_TEST_WAREHOUSE_REGION' is set")
	}

	suffix := time.Now().UnixNano()
	serviceName := fmt.Sprintf("tf-acc-wh-%d", suffix)
	// The password is random per run and never kept: the test never connects to the service.
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("generating a password failed: %v", err)
	}
	hash := sha256.Sum256(secret)
	passwordHash := base64.StdEncoding.EncodeToString(hash[:])

	initialName := fmt.Sprintf("tf-acc-wh-%d", suffix)
	renamed := fmt.Sprintf("tf-acc-wh-%d-renamed", suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccClickHousePreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: warehouseAccConfig(serviceName, region, passwordHash, initialName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("clickhouse_warehouse.test", "warehouse_id", "clickhouse_service.primary", "warehouse_id"),
					resource.TestCheckResourceAttrPair("clickhouse_warehouse.test", "id", "clickhouse_service.primary", "warehouse_id"),
					resource.TestCheckResourceAttr("clickhouse_warehouse.test", "name", initialName),
				),
			},
			{
				Config: warehouseAccConfig(serviceName, region, passwordHash, renamed),
				// A rename must update in place: a replace would also PATCH and pass the name check.
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("clickhouse_warehouse.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("clickhouse_warehouse.test", "name", renamed),
			},
			{
				ResourceName:      "clickhouse_warehouse.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func warehouseAccConfig(serviceName, region, passwordHash, warehouseName string) string {
	return fmt.Sprintf(`
resource "clickhouse_service" "primary" {
  name           = %q
  cloud_provider = "aws"
  region         = %q
  idle_scaling   = true
  idle_timeout_minutes = 5

  ip_access = [
    {
      source      = "192.0.2.1/32"
      description = "Documentation address, never reachable"
    }
  ]

  min_replica_memory_gb = 8
  max_replica_memory_gb = 8

  password_hash = %q
}

resource "clickhouse_warehouse" "test" {
  warehouse_id = clickhouse_service.primary.warehouse_id
  name         = %q
}
`, serviceName, region, passwordHash, warehouseName)
}
