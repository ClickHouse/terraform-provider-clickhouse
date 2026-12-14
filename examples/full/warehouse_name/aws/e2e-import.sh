#!/usr/bin/env bash
# Checks that warehouse_name is read back from the API on import, and that the
# plan after import keeps it: the provider rejects a configured warehouse_name
# that differs from the one in state.
#
# Run from the example directory, after `terraform apply`, with the same
# -var-file. Leaves state populated so the caller can still destroy.
set -euo pipefail

VAR_FILE="${1:-variables.tfvars}"
ADDR="clickhouse_service.primary"
tf() { terraform "$@" -no-color; }
fail() { echo "FAIL: $*" >&2; exit 1; }

# A failed import below would leave the service out of state. Restoring the
# pre-run state keeps it tracked so the final destroy still deletes it.
STATE_BACKUP=$(mktemp)
PLAN_OUT=$(mktemp)
PLAN_FILE=$(mktemp)
CMD_OUT=$(mktemp)

restore_state_on_failure() {
  local rc=$?
  if [ "$rc" -ne 0 ] && [ -s "$STATE_BACKUP" ]; then
    echo "restoring pre-import state so Terraform still tracks the service" >&2
    cp "$STATE_BACKUP" terraform.tfstate
  fi
  rm -f "$STATE_BACKUP" "$PLAN_OUT" "$PLAN_FILE" "$CMD_OUT"
  exit "$rc"
}
trap restore_state_on_failure EXIT

cp terraform.tfstate "$STATE_BACKUP"

name_in_state() {
  tf show -json | jq -r --arg addr "$ADDR" '
    .values.root_module.resources[]
    | select(.address == $addr)
    | .values.warehouse_name'
}

want=$(tf output -raw warehouse_name)
[ -n "$want" ] || fail "no warehouse_name output after apply"
[ "$(name_in_state)" = "$want" ] || fail "warehouse_name in state does not match the output after apply"
id=$(tf output -raw service_id)
[ -n "$id" ] || fail "no service_id output"

echo "--- re-importing $ADDR"
tf state rm "$ADDR" >"$CMD_OUT" 2>&1 || { cat "$CMD_OUT" >&2; fail "state rm failed"; }
tf import -var-file="$VAR_FILE" "$ADDR" "$id" >"$CMD_OUT" 2>&1 || { cat "$CMD_OUT" >&2; fail "import failed"; }

got=$(name_in_state)
[ "$got" = "$want" ] || fail "warehouse_name after import is '$got'; want '$want'"

echo "--- plan after import (expecting no warehouse_name change and no replacement)"
tf plan -var-file="$VAR_FILE" -out="$PLAN_FILE" >"$PLAN_OUT" 2>&1 || { cat "$PLAN_OUT" >&2; fail "plan errored after import"; }
changed=$(terraform show -json "$PLAN_FILE" | jq -r --arg addr "$ADDR" '
  .resource_changes[]?
  | select(.address == $addr)
  | select((.change.actions | index("delete")) or (.change.before.warehouse_name != .change.after.warehouse_name))
  | .address')
if [ -n "$changed" ]; then
  cat "$PLAN_OUT" >&2
  fail "plan after import wants to change warehouse_name or replace the service"
fi

echo "warehouse_name import checks passed"
