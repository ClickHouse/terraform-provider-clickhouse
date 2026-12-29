# Routing is imported by the ID of the destination it belongs to. Which rules the
# configuration declares cannot be read back, so the first apply after the import
# writes them; it changes nothing that already matches.
terraform import clickhouse_notification_routing.oncall xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
