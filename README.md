# MailWebhook CLI

`mailwebhook` is the command-line client for the MailWebhook public API. Use it to inspect and replay events, manage routes and endpoints, set up HTTPS and chat integrations, request attachment URLs, and check your project's billing plan.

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

Set `MW_API_KEY` to your MailWebhook project API key through your shell or secret manager. The CLI uses `https://app.mailwebhook.com` by default. Keep the key out of command history and shell scripts.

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

## Configure a delivery route

Save this example as `https-pair.json` and replace the example name and destination with your own values.

```json
{
  "route_name": "Example webhook",
  "endpoint_url": "https://receiver.example.test/mailwebhook"
}
```

Pass the file to `--body @FILE` to create or reuse an HTTPS endpoint and route. Use the returned `route_id` in place of `ROUTE_ID` to inspect the route or send a partial update. `--body @-` reads the JSON document from stdin.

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

## Source and licenses

Use the source link on the matching GitHub release to get the exact version of the code and build inputs. See [Contributing](CONTRIBUTING.md) to build from a checkout. The release includes the [AGPL-3.0 license](LICENSE), [Speakeasy notice](NOTICE), and [third-party notices](THIRD_PARTY_NOTICES.md).
