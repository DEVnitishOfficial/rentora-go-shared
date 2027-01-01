# Shared rule for every Rentora service: a request is denied unless the
# service's own policy lists the route for one of the caller's roles.
package rentora.authz

import rego.v1

default allow := false

allow if {
	some permission in data.rentora.permissions.permissions
	permission.method == input.method
	permission.path == input.path
	some role in permission.roles
	role in input.roles
	org_ok(role)
}

# Only the platform admin may act without belonging to an org.
org_ok(_) if input.org_id != ""

org_ok(role) if role == "platform-admin"
