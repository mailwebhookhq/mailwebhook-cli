# MailWebhook CLI

`mailwebhook` is the command-line client for the MailWebhook public API. The first release lets you list events, inspect a specific event and its delivery attempts, and check your project's billing plan.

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

## Source and licenses

Use the source link on the matching GitHub release to get the exact version of the code and build inputs. See [Contributing](CONTRIBUTING.md) to build from a checkout. The release includes the [AGPL-3.0 license](LICENSE), [Speakeasy notice](NOTICE), and [third-party notices](THIRD_PARTY_NOTICES.md).
