package clickhouse_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Covers an apply, an empty plan after it, the replacement a new address
// forces, an import and a destroy. A perpetual diff on any of those would mean
// the provider and the API disagree about what was created.
func TestAccNotificationDestinationResource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	// An organization holds one destination per address, so a fixed address
	// would make two runs against the same organization share — and destroy —
	// one destination.
	initialEmail := notificationAccEmail("destination")
	replacementEmail := notificationAccEmail("destination-replaced")

	initialConfig := notificationDestinationAccConfig(initialEmail)
	replacementConfig := notificationDestinationAccConfig(replacementEmail)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccClickHousePreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: initialConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("clickhouse_notification_destination.test", "email", initialEmail),
					resource.TestCheckResourceAttrSet("clickhouse_notification_destination.test", "id"),
					resource.TestCheckResourceAttrSet("clickhouse_notification_destination.test", "created_at"),
				),
			},
			{
				Config:   initialConfig,
				PlanOnly: true,
			},
			{
				Config: replacementConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("clickhouse_notification_destination.test", "email", replacementEmail),
					resource.TestCheckResourceAttrSet("clickhouse_notification_destination.test", "id"),
				),
			},
			{
				Config:   replacementConfig,
				PlanOnly: true,
			},
			{
				ResourceName: "clickhouse_notification_destination.test",
				ImportState:  true,
				// Every attribute is read back from the API, so the imported
				// state has to match the state the apply produced.
				ImportStateVerify: true,
				ImportStateIdFunc: notificationAccStateID("clickhouse_notification_destination.test"),
			},
		},
	})
}

// notificationAccEmail returns an address in the domain RFC 2606 reserves for
// examples, so a notification sent to it reaches nobody.
func notificationAccEmail(purpose string) string {
	return fmt.Sprintf("terraform-acc-%s-%d@example.com", purpose, time.Now().UnixNano())
}

// notificationAccStateID reads a resource's state ID for an import step.
func notificationAccStateID(address string) func(*terraform.State) (string, error) {
	return func(state *terraform.State) (string, error) {
		resourceState, ok := state.RootModule().Resources[address]
		if !ok || resourceState.Primary == nil || resourceState.Primary.ID == "" {
			return "", fmt.Errorf("%s has no state ID for import", address)
		}
		return resourceState.Primary.ID, nil
	}
}

func notificationDestinationAccConfig(email string) string {
	return fmt.Sprintf(`
resource "clickhouse_notification_destination" "test" {
  email = %q
}
`, email)
}
