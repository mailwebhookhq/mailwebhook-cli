# Contributing

## Public OpenAPI contract

The CLI uses [the public OpenAPI contract](api/openapi.json). It describes the 27 supported HTTP operations on 19 paths and authenticates with a project API key in the `X-API-Key` header.

When updating the contract:

1. Compare changes against the supported public API. Preserve JSON field names, path and query parameters, required and nullable fields, validation constraints, defaults, and response statuses.
2. Keep operation IDs stable. Update the inventory test when the supported method and path set or documented statuses intentionally change.
3. Include only schemas used by the public operations. Use customer-facing descriptions and synthetic examples with reserved domains and clearly fictional credentials. Review this text as part of the CLI interface because generators can carry it into help, source, and docs.
4. Keep application implementation notes and working API exports in local ignored storage. The checked-in contract must stand on its own. Apply CLI-specific generator adjustments through the generation overlay when that is available.

From the repository root, run the standard-library contract test:

```sh
go test tests/contract/public_test.go
```
