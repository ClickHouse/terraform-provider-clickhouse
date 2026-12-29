package clickhouse_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Covers an apply, an empty plan after it, a rule set that changes, an import
// and a destroy. The updated rule set swaps the notification type as well as
// the effect, so the apply has to hand the old type back to the organization's
// default rather than only overwrite one entry.
func TestAccNotificationRoutingResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	serviceID := os.Getenv("CLICKHOUSE_TEST_SERVICE_ID")
	email := notificationAccEmail("routing")

	initialConfig := notificationRoutingAccConfig(email, "enabled", "service_backup_failed", serviceID)
	updatedConfig := notificationRoutingAccConfig(email, "disabled", "service_metrics_too_many_parts", serviceID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccClickHousePreCheck(t, "CLICKHOUSE_TEST_SERVICE_ID") },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: initialConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"clickhouse_notification_routing.test", "id",
						"clickhouse_notification_routing.test", "destination_id",
					),
					resource.TestCheckResourceAttrPair(
						"clickhouse_notification_routing.test", "destination_id",
						"clickhouse_notification_destination.test", "id",
					),
					resource.TestCheckResourceAttr("clickhouse_notification_routing.test", "rules.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs("clickhouse_notification_routing.test", "rules.*", map[string]string{
						"effect":          "enabled",
						"notifications.#": "1",
						"notifications.0": "service_backup_failed",
						"resources.#":     "1",
						"resources.0":     serviceID,
					}),
				),
			},
			{
				Config:   initialConfig,
				PlanOnly: true,
			},
			{
				Config: updatedConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("clickhouse_notification_routing.test", "rules.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs("clickhouse_notification_routing.test", "rules.*", map[string]string{
						"effect":          "disabled",
						"notifications.0": "service_metrics_too_many_parts",
					}),
				),
			},
			{
				Config:   updatedConfig,
				PlanOnly: true,
			},
			{
				ResourceName: "clickhouse_notification_routing.test",
				ImportState:  true,
				// An import brings a destination's routing under management;
				// which rules the configuration declares is not something the
				// stored entries can answer, so there is nothing to verify the
				// imported state against.
				ImportStateVerify: false,
				ImportStateIdFunc: notificationAccStateID("clickhouse_notification_routing.test"),
			},
		},
	})
}

func notificationRoutingAccConfig(email, effect, notification, resourceID string) string {
	return fmt.Sprintf(`
resource "clickhouse_notification_destination" "test" {
  email = %q
}

resource "clickhouse_notification_routing" "test" {
  destination_id = clickhouse_notification_destination.test.id

  rules = [
    {
      effect        = %q
      notifications = [%q]
      resources     = [%q]
    },
  ]
}
`, email, effect, notification, resourceID)
}
