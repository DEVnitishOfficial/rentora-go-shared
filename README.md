# rentora-go-shared

Shared Go code for every Rentora service. It holds the security rules in one place, so each service does not rewrite them.

| Package | What it does |
|---|---|
| `auth` | Checks the Keycloak token and says who is calling |
| `authz` | Asks OPA whether the role may use the route. Default is no |
| `database` | Limits every query to one org with row-level security |
| `events` | Sends and receives events without losing or repeating them |
| `contract` | Turns the API contract into login, role and input checks |
| `peer` | Asks another service a question with the caller's own login |
| `orgstatus` | Lets a suspended owner look, but not change |
| `files`, `images` | Private uploads to S3, redrawn to remove hidden data |
| `migrations`, `input`, `paging` | Table updates, tidy text, long lists |
| `apierror` | The one error shape. Internal details never reach the caller |
| `logger` | JSON logs that hide phone, email, ID numbers and tokens |
| `httpserver` | Router, health checks, timeouts, clean shutdown |
| `requestid`, `config`, `clock` | Request IDs, settings, the date in India |
| `testdb`, `apitest` | For tests: databases, logins, and replies checked against the contract |

## Commands

```
task check              # lint and unit tests
task test:integration   # needs `task up` in the workspace
```

How to use it in a service: [docs/usage.md](docs/usage.md)
