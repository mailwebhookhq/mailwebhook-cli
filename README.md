# MailWebhook CLI

`mailwebhook` is the command-line client for all 43 MailWebhook public API operations. Use it to manage mailboxes, routes, endpoints, and project credentials, inspect and replay events, set up HTTPS and chat integrations, request attachment URLs, and check your project's billing plan.

## Install

Download the archive for your platform and `checksums.txt` from the same [GitHub release](https://github.com/mailwebhookhq/mailwebhook-cli/releases).

| Platform | Archive suffix | Executable |
|---|---|---|
| macOS with Apple silicon | `_darwin_arm64.tar.gz` | `mailwebhook` |
| Linux x86-64 | `_linux_amd64.tar.gz` | `mailwebhook` |
| Windows x86-64 | `_windows_amd64.zip` | `mailwebhook.exe` |

Compare the archive hash with its entry in `checksums.txt` before extracting it. Replace `ARCHIVE` with the downloaded file name.

- macOS uses `shasum -a 256 ARCHIVE`.
- Linux uses `sha256sum ARCHIVE`.
- Windows PowerShell uses `Get-FileHash ARCHIVE -Algorithm SHA256`.

Extract the archive. Run `./mailwebhook --help` on macOS and Linux or `.\mailwebhook.exe --help` in PowerShell. Move the executable to a directory on your `PATH` to call it from other directories.

## Inspect a failed delivery

Set `MW_API_KEY` to your MailWebhook project API key through your shell or secret manager. The CLI uses `https://app.mailwebhook.com` by default. Keep the key out of command history and shell scripts. Use a key with `event:read` for these reads and `event:write` for replay. When scopes are enforced, a valid key without a required permission receives HTTP 403 (`auth.insufficient_scope`). The public contract lists each operation's required permissions. [Public OpenAPI contract](api/openapi.json)

```sh
mailwebhook events list --status failed --limit 20 -o json
mailwebhook events get EVENT_ID -o json
mailwebhook events attempts EVENT_ID -o json
```

Use the `id` of an event from the first command in place of `EVENT_ID`. If the list returns a `next_cursor`, pass it unchanged with `--cursor` on the next call and keep the same filters. To inspect your plan, usage, and remaining quotas, run `mailwebhook billing plan -o json`.

## Replay a delivery

Inspect the existing attempts, request a replay, then check the attempts again.

```sh
mailwebhook events attempts EVENT_ID -o json
mailwebhook events replay EVENT_ID -o json
mailwebhook events attempts EVENT_ID -o json
```

The replay response reports whether the replay was queued. Use `events attempts` to check the delivery result as it becomes available.

## Manage mailboxes

Use `mailboxes` for connected mailbox settings, connection tests, and backfill controls. Use `hosted-mailboxes` to manage hosted mailboxes and their addresses. A key with `mailbox:read` can list both types of mailbox and check backfill status. Connection tests and changes require `mailbox:write`, which also covers those reads.

```sh
mailwebhook mailboxes list -o json
mailwebhook mailboxes test MAILBOX_ID -o json
mailwebhook mailboxes backfill-status MAILBOX_ID -o json
mailwebhook hosted-mailboxes list -o json
```

Use `backfill-start`, `backfill-pause`, `backfill-resume`, and `backfill-cancel` to control a connected mailbox's backfill. The hosted mailbox commands `create-address`, `update-address`, and `delete-address` manage individual addresses. Pass IMAP credentials in a protected JSON file with `mailboxes create --request @FILE` or `mailboxes update MAILBOX_ID --body @FILE`. Use `@-` to read JSON from stdin. Run the command with `--help` for its request fields and required permissions.

## Configure a delivery route

Save this example as `https-pair.json` and replace the example name and destination with your own values.

```json
{
  "route_name": "Example webhook",
  "endpoint_url": "https://receiver.example.test/mailwebhook"
}
```

Pass the file to `--body @FILE` to create or reuse an HTTPS endpoint and route. Use a key with both `endpoint:write` and `route:write` for onboarding. Use the returned `route_id` in place of `ROUTE_ID` to inspect the route or send a partial update. `--body @-` reads the JSON document from stdin.

```sh
mailwebhook onboarding https-route-pair --body @https-pair.json -o json
mailwebhook routes get ROUTE_ID -o json
printf '%s\n' '{"enabled":false}' | mailwebhook routes update ROUTE_ID --body @- -o json
```

An update body contains only the fields you want to change. If a timeout or a dropped connection interrupts a write, use `routes get` or `endpoints get` to check known IDs and `routes list` or `endpoints list` to look for newly created resources before retrying. For an interrupted replay, check `events attempts EVENT_ID` before submitting another replay.

## Request an attachment URL

Use the message and attachment identifiers to request a time-limited download URL.

```sh
mailwebhook attachments url MESSAGE_ID ATTACHMENT_ID --ttl-seconds 300 -o json
```

The JSON response contains `url` and `expires_at`, plus any supplied `method` and `headers`. To download the attachment, use the URL before it expires and follow the returned method and headers. URLs are single-use by default. Pass `--multi-use` to request reuse and an integer from 60 through 86400 for `--ttl-seconds` to request a TTL. Treat the signed URL and any download credentials as secrets and keep the response out of logs.

## Manage project API keys

Use a key with `project:read` to list each key's `id`, `enabled` state, and selected `scopes`. Key creation, rename, disablement, and reset require `project:admin`. Creating a key requires an explicit, nonempty list of case-sensitive scopes. For example, issue a key with `event:read` for read-only event automation.

```sh
mailwebhook api-keys list -o json
mailwebhook api-keys create --name 'New automation key' --scopes event:read -o json
mailwebhook api-keys rename API_KEY_ID --name 'Delivery automation' -o json
```

Repeat `--scopes` to select additional grants. Creation leaves existing enabled keys usable and returns the new key's one-time `api_key.secret`. Keep stdout out of logs and save the value directly to a secret manager. Set `MW_API_KEY` from the saved value and verify it with `mailwebhook events list --limit 1 -o json` before switching your automation to it. To change scopes, create a replacement key and switch over before disabling the old key by ID.

```sh
mailwebhook api-keys disable OLD_API_KEY_ID
```

Use reset only when you intend to disable every previously enabled key, including the calling key. Reset creates a replacement with `project:admin`. Save the one-time `api_key.secret` from the response and update your clients with the replacement.

```sh
mailwebhook api-keys reset --request '{"api_key_name":"replacement"}' -o json
```

If the reset response is lost, the calling key may already be disabled and the replacement secret is unrecoverable. Use `api-keys list` with a valid project credential to inspect the key state before deciding whether to reset again. If you have no valid credential, contact the project administrator for recovery.

## Rotate a webhook signing secret

Inspect the current metadata, then create a pending signing secret. Omit `--request` to have MailWebhook generate the key identifier.

```sh
mailwebhook signing-secrets get -o json
mailwebhook signing-secrets rotate --request '{"kid":"next"}' -o json
```

Store the one-time `secret` securely and configure the receiving systems to verify with the pending key identifier before activation. Activate separately once your receivers are ready. The activation response includes the activated metadata, `retired_kid`, and `updated_route_count`.

```sh
mailwebhook signing-secrets activate -o json
mailwebhook signing-secrets get -o json
```

If rotation is interrupted, use `signing-secrets get` to inspect the pending metadata before trying again. `get` returns metadata only. If a pending rotation exists and you cannot use it, discard it before requesting a new rotation. Discarding a pending rotation leaves the active secret in use.

```sh
mailwebhook signing-secrets discard-pending
```

## Source and licenses

Use the source link on the matching GitHub release to get the exact version of the code and build inputs. See [Contributing](CONTRIBUTING.md) to build from a checkout. The release includes the [AGPL-3.0 license](LICENSE), [Speakeasy notice](NOTICE), and [third-party notices](THIRD_PARTY_NOTICES.md).
