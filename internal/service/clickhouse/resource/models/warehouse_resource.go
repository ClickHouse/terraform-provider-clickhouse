package models

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// WarehouseResourceModel is the Terraform state model for the clickhouse_warehouse resource.
type WarehouseResourceModel struct {
	ID          types.String `tfsdk:"id"`
	WarehouseID types.String `tfsdk:"warehouse_id"`
	Name        types.String `tfsdk:"name"`
}
