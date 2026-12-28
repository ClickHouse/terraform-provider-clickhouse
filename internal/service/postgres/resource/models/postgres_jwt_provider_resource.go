package models

import "github.com/hashicorp/terraform-plugin-framework/types"

type PostgresJWTProviderResourceModel struct {
	PostgresID types.String `tfsdk:"postgres_id"`
	ID         types.String `tfsdk:"id"`
	Issuer     types.String `tfsdk:"issuer"`
	Audience   types.String `tfsdk:"audience"`
	JWKSURL    types.String `tfsdk:"jwks_url"`
	Subjects   types.Map    `tfsdk:"subjects"`
	CreatedAt  types.String `tfsdk:"created_at"`
}
