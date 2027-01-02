# Using go-shared in a service

## A request, from start to end

```go
rules, _ := contract.Load(spec)                 // the service's OpenAPI file
checks, _ := rules.Guard(ctx, log, verifier)    // login, role, input
v1 := httpserver.NewRouter(log, ready).Group("", checks...)

// In a handler, only the caller's own org is visible:
caller, _ := auth.From(ctx)
err := database.InOrg(ctx, pool, caller.OrgID, func(tx pgx.Tx) error { ... })
```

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

They come from `x-allowed-roles` in the contract. A route without it returns 403.

## Asking another service

```go
err := peer.Service("http://property:8080").Get(ctx, "/v1/units/"+id, &unit)
```

It sends the owner's own login, so the other service does its own checks.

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
- `org_id` in the token comes from Keycloak, where only an admin can set it. See `rentora-iam`.
