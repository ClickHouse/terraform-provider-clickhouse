package clickhouse_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccDashboardResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	serviceID := os.Getenv("CLICKHOUSE_TEST_SERVICE_ID")
	database := os.Getenv("CLICKHOUSE_TEST_DATABASE")
	if database == "" {
		database = "default"
	}

	suffix := time.Now().UnixNano()
	queryName := fmt.Sprintf("tf-acc-dashboard-query-%d", suffix)
	initialName := fmt.Sprintf("tf-acc-dashboard-%d", suffix)
	updatedName := initialName + "-updated"

	initialConfig := dashboardAccInitialConfig(serviceID, database, queryName, initialName)
	updatedConfig := dashboardAccUpdatedConfig(serviceID, database, queryName, updatedName)

	var dashboardID string
	checkStableDashboardID := func(state *terraform.State) error {
		resourceState, ok := state.RootModule().Resources["clickhouse_dashboard.test"]
		if !ok || resourceState.Primary == nil || resourceState.Primary.ID == "" {
			return fmt.Errorf("clickhouse_dashboard.test has no state ID")
		}
		if dashboardID == "" {
			dashboardID = resourceState.Primary.ID
			return nil
		}
		if resourceState.Primary.ID != dashboardID {
			return fmt.Errorf("dashboard ID changed from %q to %q during update", dashboardID, resourceState.Primary.ID)
		}
		return nil
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccClickHousePreCheck(t, "CLICKHOUSE_TEST_SERVICE_ID") },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: initialConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStableDashboardID,
					resource.TestCheckResourceAttr("clickhouse_dashboard.test", "name", initialName),
					resource.TestCheckResourceAttrSet("clickhouse_dashboard.test", "id"),
				),
			},
			{
				Config:   initialConfig,
				PlanOnly: true,
			},
			{
				Config: updatedConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					checkStableDashboardID,
					resource.TestCheckResourceAttr("clickhouse_dashboard.test", "name", updatedName),
				),
			},
			{
				Config:   updatedConfig,
				PlanOnly: true,
			},
			{
				ResourceName:      "clickhouse_dashboard.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					resourceState, ok := state.RootModule().Resources["clickhouse_dashboard.test"]
					if !ok || resourceState.Primary == nil || resourceState.Primary.ID == "" {
						return "", fmt.Errorf("clickhouse_dashboard.test has no state ID for import")
					}
					return serviceID + ":" + resourceState.Primary.ID, nil
				},
			},
		},
	})
}

func dashboardAccInitialConfig(serviceID, database, queryName, dashboardName string) string {
	return fmt.Sprintf(`
resource "clickhouse_saved_query" "test" {
  service_id = %q
  name       = %q
  sql        = "SELECT 42 AS answer"
  database   = %q
}

resource "clickhouse_dashboard" "test" {
  service_id = %q
  name       = %q

  config_json = jsonencode({
    dashboardObjects = {
      notes = {
        id = "notes"
        config = {
          type      = "text"
          elementId = "notes"
          text      = "Created by Terraform"
        }
      }
    }
    dashboardObjectPositions = {
      notes = { x = 0, y = 0, w = 12, h = 2 }
    }
  })
}
`, serviceID, queryName, database, serviceID, dashboardName)
}

func dashboardAccUpdatedConfig(serviceID, database, queryName, dashboardName string) string {
	return fmt.Sprintf(`
resource "clickhouse_saved_query" "test" {
  service_id = %q
  name       = %q
  sql        = "SELECT 42 AS answer"
  database   = %q
}

resource "clickhouse_dashboard" "test" {
  service_id = %q
  name       = %q

  config_json = jsonencode({
    dashboardObjects = {
      answer = {
        id = "answer"
        config = {
          type                = "bigStat"
          elementId           = "answer"
          queryId             = clickhouse_saved_query.test.id
          title               = "Answer"
          subtitle            = ""
          parameters          = {}
          queryRequestTimeout = { type = "constant", value = 300 }
          format              = { enabled = false, type = "number" }
        }
      }
    }
    dashboardObjectPositions = {
      answer = { x = 0, y = 0, w = 6, h = 4 }
    }
    dashboardFilters = {
      config = {}
    }
    settings = {
      rowLimit = 100
    }
  })
}
`, serviceID, queryName, database, serviceID, dashboardName)
}
