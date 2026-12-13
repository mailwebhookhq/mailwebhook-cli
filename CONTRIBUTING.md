# Contributing

## Public OpenAPI contract

The CLI uses [the public OpenAPI contract](api/openapi.json). It describes the 43 supported HTTP operations on 30 paths and authenticates with a project API key in the `X-API-Key` header. Each operation declares its minimum permissions in `x-required-scopes`.

When updating the contract:

1. Compare changes against the supported public API. Preserve JSON field names, path and query parameters, required and nullable fields, validation constraints, defaults, required scopes, and response statuses.
2. Keep operation IDs stable. Update the inventory test when the supported method and path set or documented statuses intentionally change.
3. Include only schemas used by the public operations. Use customer-facing descriptions and synthetic examples with reserved domains and clearly fictional credentials. Review this text as part of the CLI interface because generators can carry it into help, source, and docs.
4. Keep application implementation notes and working API exports in local ignored storage. The checked-in contract must stand on its own. Apply CLI-specific generator adjustments through the generation overlay when that is available.

From the repository root, run the standard-library contract test:

```sh
go test tests/contract/public_test.go
```

## Generate and build the CLI

The checked-in Go source includes all 43 operations in phase 4. From a public checkout, run the following commands.

```sh
make build
bin/mailwebhook --help
```

The Makefile selects Go 1.27.1. A normal build downloads public Go dependencies as needed. Generation also uses Bash, curl, tar, shasum, patch and rsync.

```sh
make generate PHASE=4
make check-generated PHASE=4
go test ./internal/generation ./tests/contract
```

The generation script verifies the Speakeasy v2.969.8 source archive and applies the generator patches in `generation/`. The patches preserve successful dry runs and distinguish omitted request bodies from explicit JSON null. The script applies the compatibility overlay to the full contract, then reads `generation/commands.yaml` to select and name the operations for the requested phase. It compiles the result before updating generated files. `make check-generated` regenerates into temporary storage and reports source drift.

Use a disposable checkout to generate and build another phase. Phases 1 through 4 expose 4, 18, 27, and 43 API commands respectively. To change the checked-in candidate, regenerate the desired phase and review the generated changes together. Keep the Go source and generated notices together. The generated code is licensed under AGPL-3.0-only.

## CLI configuration

Export `MW_API_KEY` in the shell or through your CI secret manager before making API requests. Use `MW_API_URL` to override the default endpoint `https://app.mailwebhook.com`. It must be an absolute HTTPS base URL without user information, a query, or a fragment. Explicit `--api-key-auth` and `--server-url` flags take precedence. Help and version work offline. The CLI declines redirects to a different origin and leaves retrying a write to the caller.

## Test release candidates

`make test` builds and tests the phase in `generation/active-phase`. Use `make test-candidate PHASE=3` to test the earlier phase 3 command set in a temporary public-only checkout. Add the corresponding Go build tag to test files for operations introduced in phase 2 or later.

Run the executable HTTPS tests on Linux, where the harness can give the child process a trusted loopback certificate without modifying system trust. Run `make verify PHASE=N` before promoting a phase. This gate uses jq, checks regeneration, and requires a passing wire test named `TestOperation_<operationId>` in `tests/cli` for every operation in the phase.

## Qualify a release archive

Use GoReleaser v2.20.4 from a clean checkout. The release workflow uses the same pinned version.

```sh
make verify PHASE=4
goreleaser release --snapshot --clean
go test -count=1 ./tests/cli -run '^TestArchiveSmoke$' -cli-archive "$PWD"/dist/mailwebhook_*_linux_amd64.tar.gz
```

Select the archive for the OS and architecture running the smoke test. The test checks the archive contents and executes the extracted binary. Linux uses a per-process trust anchor for the HTTPS read. The disposable macOS and Windows release runners trust a test certificate for the duration of that check and then remove it.

Use the [CLI release workflow](https://github.com/mailwebhookhq/mailwebhook-cli/actions/workflows/release.yml) from `main` to qualify all three archives together. A snapshot leaves the archives and checksums attached to the workflow run. Publication requires an existing version tag on `main` and an explicit publish selection. GitHub publishes the archives tested by the three smoke jobs and links to the source revision used to build them.
