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

## Generate and build the CLI

The checked-in Go source is the phase 1 candidate. From a public checkout, run:

```sh
make build
bin/mailwebhook --help
```

The Makefile selects Go 1.27.1. A normal build downloads public Go dependencies as needed. Generation also uses Bash, curl, tar, shasum and rsync.

```sh
make generate PHASE=1
make check-generated PHASE=1
go test ./internal/generation ./tests/contract
```

The generation script downloads and verifies the Speakeasy v2.969.8 source archive. It applies the compatibility overlay in strict mode to the full contract, then reads `generation/commands.yaml` to select and name the operations for the requested phase. It compiles the result before updating generated files. `make check-generated` regenerates into temporary storage and reports source drift.

Use a disposable checkout to generate and build phase 2 or 3. The phases expose 4, 18 and 27 API commands respectively. To change the checked-in candidate, regenerate the desired phase and review the generated changes together. Keep the Go source and generated notices together. The local generation command elects AGPL-3.0-only for the generated output. Confirm the distribution license before publishing that output.
