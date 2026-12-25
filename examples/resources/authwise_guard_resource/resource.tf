# A subnet behind the network: reachable once a node serves it
# (authwise_guard_resource_nodes) and a node is granted it.
resource "authwise_guard_resource" "office_lan" {
  tenant_id    = "t-01" # the kit tenant Guard is on
  network_id   = authwise_guard_network.office.guard_network_id
  display_name = "Office LAN"
  kind         = "subnet"
  address      = "10.20.0.0/16"
}

# One database on a host, and only its port. Without ports, a grant of the
# resource gives every port of the address.
resource "authwise_guard_resource" "orders_db" {
  tenant_id    = "t-01"
  network_id   = authwise_guard_network.office.guard_network_id
  display_name = "Orders database"
  kind         = "host"
  address      = "10.0.5.12"

  ports = [
    { protocol = "tcp", from = 5432, to = 5432 },
  ]
}
