# rentora-go-shared

Shared Go code for every Rentora service. It holds the security rules in one place, so each service does not rewrite them.

| Package | What it does |
|---|---|
| `auth` | Checks the Keycloak token and says who is calling |
| `authz` | Asks OPA whether the role may use the route. Default is no |
| `database` | Limits every query to one org with row-level security |
| `events` | Sends and receives events without losing or repeating them |
| `apierror` | The one error shape. Internal details never reach the caller |
| `logger` | JSON logs that hide phone, email, ID numbers and tokens |
| `httpserver` | Router, health checks, timeouts, clean shutdown |
| `requestid`, `config`, `testdb` | Request IDs, settings, test databases |

## Commands

```
task check              # lint and unit tests
task test:integration   # needs `task up` in the workspace
```

How to use it in a service: [docs/usage.md](docs/usage.md)
