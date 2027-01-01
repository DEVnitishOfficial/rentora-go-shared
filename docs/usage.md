# Using go-shared in a service

## A request, from start to end

```go
r := httpserver.NewRouter(log, map[string]httpserver.Check{"db": pool.Ping})
v1 := r.Group("/v1", auth.Middleware(verifier, log), authz.Middleware(policy, log))

v1.GET("/renters", func(c *gin.Context) {
    ctx := c.Request.Context()
    caller, _ := auth.From(ctx)
    err := database.InOrg(ctx, pool, caller.OrgID, func(tx pgx.Tx) error {
        // Only this org's rows are visible here.
        return nil
    })
    if err != nil {
        apierror.Abort(c, log, err)
        return
    }
})
```

Order matters: `auth` first, then `authz`.

## Every table with org data needs this

```sql
ALTER TABLE renters ENABLE ROW LEVEL SECURITY;
ALTER TABLE renters FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON renters
  USING      (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid)
  WITH CHECK (org_id = NULLIF(current_setting('app.org_id', true), '')::uuid);
```

If you forget it, PostgreSQL does **not** hide other orgs' rows.

## Permissions

```rego
package rentora.permissions
import rego.v1

permissions contains {"method": "GET", "path": "/v1/renters", "roles": ["org-owner"]}
```

A route that is not listed returns 403.

## Sending an event

```go
e, err := events.New("lease.started", caller.OrgID, leaseStarted{LeaseID: id})
// then, inside the same database.InOrg that saves the lease:
err = events.Save(ctx, tx, e)
```

If saving the lease fails, no event is sent. If the event broker is down, the event waits and is sent later.

- Events can arrive out of order. Compare `OccurredAt` when order matters.
- Put IDs, dates and amounts in an event, never names or phone numbers.

## Limits to know

- The logger hides fields **by name**. It cannot see inside a struct or a message, so never log a whole renter.
- The token needs an `org_id` claim. Step 2 adds it in Keycloak, where users must not be able to edit it.
