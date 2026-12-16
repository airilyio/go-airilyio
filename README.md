# airily.io Go SDK

Inspect accounts and instances, track provisioning and read metered usage from a
trusted Go service. The SDK covers all ten operations in the
[airily.io v1 API](openapi/openapi.yaml) and uses only the Go standard library.

**Developer preview · v0.1.0**

airily.io is in Private Alpha. Live requests require an API-enabled deployment
and a short-lived human access token issued by its platform identity service.
A Console invitation alone does not grant API access. This preview has no
public hosted API endpoint, interactive login or independent agent credentials.

## Install

Use Go 1.24 or later.

```sh
go get github.com/airilyio/go-airilyio@v0.1.0
```

The package name is `airilyio`. Supply the trusted HTTPS origin without a path
and the raw token without a Bearer prefix through your application's secret
manager. The example reads them from the environment. Local development also
allows HTTP on `127.0.0.1` and `[::1]`. Never accept an origin from an untrusted
request or log credentials.

## List accounts

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os"

    "github.com/airilyio/go-airilyio"
)

func main() {
    client, err := airilyio.New(
        os.Getenv("AIRILYIO_API_ORIGIN"),
        os.Getenv("AIRILYIO_ACCESS_TOKEN"),
    )
    if err != nil {
        log.Fatal(err)
    }
    page, err := client.ListAccounts(context.Background(), airilyio.PageOptions{Limit: 10})
    if err != nil {
        log.Fatal(err)
    }
    for _, account := range page.Accounts {
        fmt.Println(account.ID)
    }
}
```

Choose the intended account explicitly. Each request checks current membership
and grants. For subsequent pages, pass `NextCursor` unchanged in
`PageOptions.After` with the same account and filters. Stop at an empty cursor.
The default page size is 20, with a maximum of 50.

## Choose an operation

| Task | Client methods |
| --- | --- |
| Browse resources | `ListAccounts`, `ListInstances`, `GetInstance` |
| Provision and track | `CreateInstance`, `GetOperation` |
| Read measurements and test balances | `ListUsageEvents`, `GetBillingLedger` |
| Bind a Scoplen Team organization | `GetTeamOrganizationBinding`, `StartTeamOrganizationBinding`, `CompleteTeamOrganizationBinding` |

- Provisioning depends on deployment capabilities and capacity. Confirm the
  account, offering, region and potential cost before writing. Save the
  operation ID from the receipt. Check the operation and observed instance
  state before reporting readiness.
- Preserve decimal strings for quantities and amounts. The ledger is available
  only on a loopback development deployment with test billing enabled.
- A binding lookup returns `nil, nil` for an unbound instance. Keep the attempt
  ID and `ConsoleURL` private. Have the native organization owner review and
  approve the link before expiry. A completion with `Status == "pending"`
  still requires approval. Check the final organization ID.

## Handle failures

Each call is bounded by the earlier of the context deadline and 20 seconds.
The SDK refuses redirects and does not automatically retry writes. Inspect
`*airilyio.Error` with `errors.As` for `Code`, `Status`, `Uncertain` and
`RetryAfterSeconds`.

Persist a unique idempotency key matching `^[a-z0-9][a-z0-9_-]{0,95}$` before
creating an instance or starting a binding. A timeout, lost receipt or
`Uncertain` error can mean the write already took effect. A binding can reach
the native service before a second authorization check fails. Reconcile the
original operation or association first. If an authorized retry is needed,
preserve the actor, account, request and key. For binding completion, reuse the
same attempt. Never generate a new key to bypass a conflict.

## Verify a checkout

Run `go test -race ./...` and `go vet ./...` for local checks. The tests use
loopback HTTP servers and require no deployment credentials. Run
`bash openapi/verify.sh` to compare the bundled contract with its pinned
[public source](https://github.com/airilyio/airilyio/blob/f1471bba89d9a1821dc549cc1fdaa1f138934ab9/openapi.yaml).
Run `uv run --with openapi-spec-validator==0.9.0 python openapi/check.py`
to verify the OpenAPI document and Go method coverage.

[CLI and agent skill](https://github.com/airilyio/airilyio) · [Apache 2.0](LICENSE)
