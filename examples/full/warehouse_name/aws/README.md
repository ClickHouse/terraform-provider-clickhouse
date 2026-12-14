## AWS named warehouse example

The Terraform code deploys following resources:
- 1 ClickHouse service on AWS, the primary service of a new data warehouse whose name is set with `warehouse_name`

The ClickHouse service will be reachable from anywhere on the internet.

## How to run

- Rename `variables.tfvars.sample` to `variables.tfvars` and fill in all needed data.
- Run `terraform init`
- Run `terraform <plan|apply> -var-file=variables.tfvars`
