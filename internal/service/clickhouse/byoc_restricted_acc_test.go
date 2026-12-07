package clickhouse_test

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

func byocRestrictedAccConfig(apiURL, displayName string) string {
	return byocAccProviderConfig(apiURL) + fmt.Sprintf(`
resource "clickhouse_byoc_infrastructure" "test" {
  region_id    = "us-east-1"
  account_id   = "999999999999"
  display_name = %q
  access_model = "restricted"

  restricted_facts = {
    cluster_name       = "ra-cluster"
    availability_zones = ["us-east-1a", "us-east-1b", "us-east-1c"]
    image_mode         = "direct"
    executor_role_arn  = "arn:aws:iam::999999999999:role/executor"
    node_role_arns     = ["arn:aws:iam::999999999999:role/node"]
    data_bucket        = "ra-data"
    backup_bucket      = "ra-backup"
    storage_role_arn   = "arn:aws:iam::999999999999:role/storage"
    enable_monitoring  = false
  }
}

resource "clickhouse_byoc_enrollment_token" "test" {
  byoc_id     = clickhouse_byoc_infrastructure.test.id
  ttl_seconds = 7200
}

resource "clickhouse_byoc_infrastructure_ready" "test" {
  byoc_id = clickhouse_byoc_infrastructure.test.id

  # Stands in for the connector installation that redeems the token.
  depends_on = [clickhouse_byoc_enrollment_token.test]
}

data "clickhouse_byoc_infrastructure" "test" {
  id         = clickhouse_byoc_infrastructure_ready.test.id
}
`, displayName)
}

// TestAccByocInfrastructureRestricted covers the restricted-access flow end
// to end: registration returns while awaiting the connector, the token is
// minted once (after the trust-admission conflict) and never on refresh, the
// readiness gate waits for the connector, and the API-refused endpoints
// (tags, customer-authorized access) are never called.
func TestAccByocInfrastructureRestricted(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newByocMockAPI(t)
	mock.tokenConflicts = 1
	tracker := &byocIDTracker{}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             mock.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: byocRestrictedAccConfig(mock.server.URL, "tf-acc-byoc-ra"),
				Check: resource.ComposeAggregateTestCheckFunc(
					tracker.checkStable,
					mock.checkCreateCount(1),
					mock.checkTokensMinted(1),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "access_model", "restricted"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "state", api.ByocStateAwaitingConnector),
					resource.TestCheckNoResourceAttr("clickhouse_byoc_infrastructure.test", "restricted_facts.platform_node_group"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "restricted_facts.image_mode", "direct"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "restricted_facts.availability_zones.#", "3"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "tags.%", "0"),
					resource.TestCheckResourceAttr("clickhouse_byoc_enrollment_token.test", "token", "enroll-byoc-mock-1-1"),
					resource.TestCheckResourceAttr("clickhouse_byoc_enrollment_token.test", "expires_at", "2026-01-01T04:00:00Z"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure_ready.test", "state", api.ByocStateReady),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.test", "access_model", "restricted"),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.test", "state", api.ByocStateReady),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.test", "connector.components.0.name", "executor"),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.test", "restricted_facts.cluster_name", "ra-cluster"),
					func(*terraform.State) error {
						call := mock.lastCreateCall()
						if err := call.requireAbsentKeys("tags", "externalId", "vpcCidrRange"); err != nil {
							return err
						}
						if call.request.RestrictedFacts == nil || call.request.RestrictedFacts.PlatformNodeGroup != nil {
							return fmt.Errorf("create must send the facts and leave platformNodeGroup to the API default: %+v", call.request.RestrictedFacts)
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if len(mock.validateBodies) != 1 || mock.validateBodies[0].RestrictedFacts == nil {
							return fmt.Errorf("the preflight validation must receive the restricted facts: %+v", mock.validateBodies)
						}
						return nil
					},
				),
			},
			{
				// The refresh picks up infra-ready; nothing is re-minted or replaced.
				Config:   byocRestrictedAccConfig(mock.server.URL, "tf-acc-byoc-ra"),
				PlanOnly: true,
			},
			{
				Config: byocRestrictedAccConfig(mock.server.URL, "tf-acc-byoc-ra-renamed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("clickhouse_byoc_infrastructure.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("clickhouse_byoc_enrollment_token.test", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					tracker.checkStable,
					mock.checkTokensMinted(1),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "display_name", "tf-acc-byoc-ra-renamed"),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "state", api.ByocStateReady),
				),
			},
			{
				Config:      byocRestrictedAccFactsConfig(mock.server.URL, `data_bucket = "ra-data-moved"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`restricted_facts.data_bucket can't change after create`),
			},
			{
				Config:      byocRestrictedAccFactsConfig(mock.server.URL, `data_bucket = "ra-data"`+"\n    platform_node_group = \"system\""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`restricted_facts.platform_node_group can't change after create`),
			},
			{
				ResourceName:      "clickhouse_byoc_infrastructure.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					mock.changeRestrictedFacts(func(f *api.ByocReportedRestrictedFacts) {
						moved := "arn:aws:iam::999999999999:role/executor-moved"
						f.ExecutorRoleArn = &moved
					})
				},
				Config:      byocRestrictedAccFactsConfig(mock.server.URL, `data_bucket = "ra-data"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`restricted_facts.executor_role_arn can't change after create`),
			},
		},
	})
}

// TestAccByocInfrastructureRestrictedImportReadsFacts imports an
// infrastructure registered outside Terraform: the import reads the whole
// registration, and a configuration that matches it plans no fact change.
func TestAccByocInfrastructureRestrictedImportReadsFacts(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newByocMockAPI(t)
	clusterName, imageMode, executorRole := "ra-cluster", api.ByocImageModeDirect, "arn:aws:iam::999999999999:role/executor"
	dataBucket, backupBucket, storageRole := "ra-data", "ra-backup", "arn:aws:iam::999999999999:role/storage"
	monitoring := false
	id := mock.seedRestricted("tf-acc-byoc-ra-renamed", api.ByocReportedRestrictedFacts{
		ClusterName:       &clusterName,
		AvailabilityZones: []string{"us-east-1a", "us-east-1b", "us-east-1c"},
		ExecutorRoleArn:   &executorRole,
		NodeRoleArns:      []string{"arn:aws:iam::999999999999:role/node"},
		ImageMode:         &imageMode,
		DataBucket:        &dataBucket,
		BackupBucket:      &backupBucket,
		StorageRoleArn:    &storageRole,
		EnableMonitoring:  &monitoring,
	})
	config := byocAccProviderConfig(mock.server.URL) + `
resource "clickhouse_byoc_infrastructure" "test" {
  region_id    = "us-east-1"
  account_id   = "999999999999"
  display_name = "tf-acc-byoc-ra-renamed"
  access_model = "restricted"

  restricted_facts = {
    cluster_name       = "ra-cluster"
    availability_zones = ["us-east-1a", "us-east-1b", "us-east-1c"]
    image_mode         = "direct"
    executor_role_arn  = "arn:aws:iam::999999999999:role/executor"
    node_role_arns     = ["arn:aws:iam::999999999999:role/node"]
    data_bucket        = "ra-data"
    backup_bucket      = "ra-backup"
    storage_role_arn   = "arn:aws:iam::999999999999:role/storage"
    enable_monitoring  = false
  }
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             mock.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       "clickhouse_byoc_infrastructure.test",
				ImportState:        true,
				ImportStateId:      id,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					attributes := states[0].Attributes
					if got := attributes["restricted_facts.image_mode"]; got != "direct" {
						return fmt.Errorf("imported image_mode = %q; want the registered direct", got)
					}
					if got := attributes["restricted_facts.availability_zones.#"]; got != "3" {
						return fmt.Errorf("imported availability_zones.# = %q; want the 3 registered zones", got)
					}
					return nil
				},
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					mock.checkCreateCount(0),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "id", id),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "restricted_facts.executor_role_arn", executorRole),
				),
			},
			{
				Config:   config,
				PlanOnly: true,
			},
			{
				Config:      strings.Replace(config, `cluster_name       = "ra-cluster"`, `cluster_name       = "other-cluster"`, 1),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`restricted_facts.cluster_name can't change after create`),
			},
			{
				Config:      strings.Replace(config, `image_mode         = "direct"`, `image_mode         = "bundle"`+"\n    image_registry     = \"registry.example.com/clickhouse\"", 1),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`restricted_facts.image_mode can't change after create`),
			},
		},
	})
}

// byocRestrictedAccFactsConfig is the infrastructure of
// byocRestrictedAccConfig, renamed, with the data bucket line replaced.
func byocRestrictedAccFactsConfig(apiURL, dataBucket string) string {
	return strings.Replace(byocRestrictedAccConfig(apiURL, "tf-acc-byoc-ra-renamed"), `data_bucket        = "ra-data"`, dataBucket, 1)
}

// TestAccByocInfrastructureRestrictedRejectsStandardOnlyAttributes covers the
// plan-time refusals: the API would reject these on create, so they must
// fail before any call.
func TestAccByocInfrastructureRestrictedRejectsStandardOnlyAttributes(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newByocMockAPI(t)
	config := func(extra string) string {
		return byocAccProviderConfig(mock.server.URL) + fmt.Sprintf(`
resource "clickhouse_byoc_infrastructure" "test" {
  region_id    = "us-east-1"
  account_id   = "999999999999"
  access_model = "restricted"
%s
  restricted_facts = {
    cluster_name     = "ra-cluster"
    image_mode       = "bundle"
    image_registry   = "registry.example.com/clickhouse"
    data_bucket      = "ra-data"
    backup_bucket    = "ra-backup"
    storage_role_arn = "arn:aws:iam::999999999999:role/storage"
    enable_monitoring = false
  }
}
`, extra)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config(`  tags = { team = "data" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`tags is not supported with access_model = "restricted"`),
			},
			{
				Config:      config(`  enable_private_link = true`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`enable_private_link is not supported`),
			},
			{
				Config:      config(`  vpc_cidr_range = "10.0.0.0/16"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`vpc_cidr_range is not supported`),
			},
			{
				Config:      strings.Replace(config(""), `cluster_name     = "ra-cluster"`, `cluster_name     = "ra-cluster "`, 1),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be empty or have\s+surrounding\s+whitespace`),
			},
		},
	})
	if got := mock.createCount(); got != 0 {
		t.Errorf("expected no create calls, got %d", got)
	}
}

// TestAccByocInfrastructureRestrictedReplacesStandard covers switching a
// standard infrastructure to restricted access in the same account and
// region: the replacement must not carry the recorded managed-VPC or BYO-VPC
// networking into the restricted create, which the API refuses.
func TestAccByocInfrastructureRestrictedReplacesStandard(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newByocMockAPI(t)
	tracker := &byocIDTracker{}

	standardConfig := func(networking string) string {
		return byocAccProviderConfig(mock.server.URL) + fmt.Sprintf(`
resource "clickhouse_byoc_infrastructure" "test" {
  region_id    = "us-east-1"
  account_id   = "999999999999"
  display_name = "tf-acc-byoc-ra-switch"
%s
  skip_preflight_validation = true
}
`, networking)
	}
	restrictedConfig := byocAccProviderConfig(mock.server.URL) + `
resource "clickhouse_byoc_infrastructure" "test" {
  region_id    = "us-east-1"
  account_id   = "999999999999"
  display_name = "tf-acc-byoc-ra-switch"
  access_model = "restricted"

  restricted_facts = {
    cluster_name       = "ra-cluster"
    image_mode         = "direct"
    executor_role_arn  = "arn:aws:iam::999999999999:role/executor"
    node_role_arns     = ["arn:aws:iam::999999999999:role/node"]
    data_bucket        = "ra-data"
    backup_bucket      = "ra-backup"
    storage_role_arn   = "arn:aws:iam::999999999999:role/storage"
    enable_monitoring  = false
  }
}
`
	networkingKeys := []string{"vpcCidrRange", "vpcId", "privateSubnetIds", "publicSubnetIds", "gcpPodCidrRangeNames", "gcpSharedVpcHostProjectId", "tags"}
	checkRestrictedReplacement := func(createCount int) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			tracker.checkReplaced,
			mock.checkCreateCount(createCount),
			resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "access_model", "restricted"),
			resource.TestCheckNoResourceAttr("clickhouse_byoc_infrastructure.test", "vpc_cidr_range"),
			resource.TestCheckNoResourceAttr("clickhouse_byoc_infrastructure.test", "vpc_id"),
			resource.TestCheckNoResourceAttr("clickhouse_byoc_infrastructure.test", "private_subnet_ids.#"),
			func(*terraform.State) error {
				call := mock.lastCreateCall()
				if call.request.RestrictedFacts == nil {
					return fmt.Errorf("restricted create payload is missing the facts: %+v", call.request)
				}
				return call.requireAbsentKeys(networkingKeys...)
			},
		)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             mock.checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: standardConfig(`  vpc_cidr_range = "172.20.0.0/16"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					tracker.checkStable,
					mock.checkCreateCount(1),
				),
			},
			{
				Config: restrictedConfig,
				Check:  checkRestrictedReplacement(2),
			},
			{
				Config:   restrictedConfig,
				PlanOnly: true,
			},
			{
				Config: standardConfig(`
  vpc_id             = "vpc-0123456789abcdef0"
  private_subnet_ids = ["subnet-aaa111", "subnet-bbb222"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					tracker.checkReplaced,
					mock.checkCreateCount(3),
					resource.TestCheckResourceAttr("clickhouse_byoc_infrastructure.test", "is_byo_vpc", "true"),
				),
			},
			{
				Config: restrictedConfig,
				Check:  checkRestrictedReplacement(4),
			},
		},
	})
}

// byocRestrictedAccReadOnlyPreCheck is testAccClickHousePreCheck without the
// mutation opt-in, for a test that only reads. Keep its target allowlist in
// step with testAccClickHousePreCheck's.
func byocRestrictedAccReadOnlyPreCheck(t *testing.T) {
	t.Helper()

	for _, name := range []string{"CLICKHOUSE_API_URL", "CLICKHOUSE_ORG_ID", "CLICKHOUSE_CLOUD_API_KEY", "CLICKHOUSE_CLOUD_API_SECRET"} {
		if strings.TrimSpace(os.Getenv(name)) == "" {
			t.Fatalf("%s must be set for ClickHouse Cloud acceptance tests", name)
		}
	}

	parsedURL, err := url.Parse(strings.TrimRight(os.Getenv("CLICKHOUSE_API_URL"), "/"))
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		t.Fatalf("CLICKHOUSE_API_URL must be a valid API URL, got %q", os.Getenv("CLICKHOUSE_API_URL"))
	}
	host := strings.ToLower(parsedURL.Hostname())
	devURL := parsedURL.Scheme == "https" && host == "api.control-plane.clickhouse-dev.com" && parsedURL.Path == "/v1"
	localURL := parsedURL.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	if !devURL && !localURL {
		t.Fatalf("refusing acceptance target %q; only api.control-plane.clickhouse-dev.com/v1 or localhost URLs are allowed (api.clickhouse.cloud and production hosts are blocked)", os.Getenv("CLICKHOUSE_API_URL"))
	}
}

// TestAccByocInfrastructureRestrictedStagingRead reads an existing
// restricted-access infrastructure from a development ClickHouse Cloud,
// through the data sources only: the provider must not call the endpoints
// the API refuses for restricted access. It never manages the infrastructure,
// so it cannot destroy it.
func TestAccByocInfrastructureRestrictedStagingRead(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}
	byocID := os.Getenv("CLICKHOUSE_TEST_BYOC_RA_INFRA_ID")
	if byocID == "" {
		t.Skip("set CLICKHOUSE_TEST_BYOC_RA_INFRA_ID to the ID of a restricted-access BYOC infrastructure in the development organization")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { byocRestrictedAccReadOnlyPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "clickhouse_byoc_infrastructure" "ra" {
  id = %q
}

data "clickhouse_byoc_infrastructures" "all" {}
`, byocID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.ra", "access_model", "restricted"),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.ra", "cloud_provider", "aws"),
					resource.TestCheckResourceAttrSet("data.clickhouse_byoc_infrastructure.ra", "state"),
					resource.TestCheckResourceAttrSet("data.clickhouse_byoc_infrastructure.ra", "restricted_facts.cluster_name"),
					resource.TestCheckResourceAttrSet("data.clickhouse_byoc_infrastructure.ra", "restricted_facts.data_bucket"),
					resource.TestCheckResourceAttr("data.clickhouse_byoc_infrastructure.ra", "tags.%", "0"),
					resource.TestCheckNoResourceAttr("data.clickhouse_byoc_infrastructure.ra", "customer_authorized_access.enabled"),
					resource.TestCheckTypeSetElemNestedAttrs("data.clickhouse_byoc_infrastructures.all", "infrastructures.*", map[string]string{
						"id":           byocID,
						"access_model": "restricted",
					}),
				),
			},
		},
	})
}
