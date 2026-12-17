# k2n-sync

Open-source desktop companion for [Kindle2Notion](https://www.kindletwonotion.com).
Plug your Kindle in over USB and k2n-sync sends your highlights file
(`documents/My Clippings.txt`) to your Kindle2Notion library. Sending the
library on to Notion stays on the site.

- One small executable per platform, no installer. Dependencies: the Go
  standard library and [Cobra](https://github.com/spf13/cobra) for the command line.
- Reads only `documents/My Clippings.txt`. Nothing else on the Kindle or the computer.
- Uploads only when the file changed (SHA-256), resumes interrupted uploads.
- Requires a Kindle2Notion account with an active plan; the server checks it.

> **Status: pre-release.** The test suite runs against a local fake server.
> It has not yet been tried with a physical Kindle, on macOS or Windows
> hardware, or against the production server.

## Download

Get the file for your system from the
[latest release](https://github.com/IvanCCO/k2n-sync/releases/latest):

| System | File |
| --- | --- |
| macOS (Apple silicon) | `k2n-sync-darwin-arm64` |
| macOS (Intel) | `k2n-sync-darwin-amd64` |
| Windows (x64) | `k2n-sync-windows-amd64.exe` |
| Windows (ARM) | `k2n-sync-windows-arm64.exe` |
| Linux (x64) | `k2n-sync-linux-amd64` |
| Linux (ARM) | `k2n-sync-linux-arm64` |

Keep it in a folder you own and can write to, so it can update itself.

### Verify the download

Every release ships a `SHA256SUMS` file and a build provenance attestation
created by GitHub Actions from this repository:

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify k2n-sync-linux-amd64 --repo IvanCCO/k2n-sync
```

### Unsigned binaries

The binaries are not code-signed yet, so the system warns on first launch.

- **macOS:** `chmod +x k2n-sync-darwin-*` and
  `xattr -d com.apple.quarantine k2n-sync-darwin-*`, or right-click → Open.
- **Windows:** SmartScreen → **More info** → **Run anyway**.
- **Linux:** `chmod +x k2n-sync-linux-*`.

## First run

1. Run `k2n-sync` in a terminal. It prints a short code and opens your
   browser. Check that the code matches, then approve the device on the site.
2. Plug in the Kindle. A local panel shows the status, and new highlights are
   sent automatically while k2n-sync is running.
3. If the drive is not found or more than one Kindle is connected, open
   **Choose folder** in the panel and paste the absolute path of the drive
   (the folder that contains `documents`). **Detect automatically** clears it.

Closing the panel does not stop k2n-sync; press Ctrl+C in the terminal. Run
one instance at a time.

| Command | What it does |
| --- | --- |
| `k2n-sync` or `k2n-sync ui` | Watches for the Kindle and opens the local panel. |
| `k2n-sync watch` | Watches without the panel. |
| `k2n-sync send` | Checks the file once and waits for the server. |
| `k2n-sync pair` | Links this computer again, even if already linked. |
| `k2n-sync update` | Installs a newer stable release, if there is one. |
| `k2n-sync version` | Prints the version without network access. |

Flags: `--folder PATH` (or `--folder auto`), `--no-browser`, `--file-token`,
`--base-url URL` (for a self-hosted or local server; plain HTTP is accepted
only on loopback).

`k2n-sync help <command>` describes each command, and `k2n-sync completion`
prints shell completion scripts. Exit codes: 0 success, 1 failure, 2 usage
error.

## Privacy and credentials

- The device token is stored in the system keychain: Keychain on macOS
  (`/usr/bin/security`), Credential Manager on Windows, Secret Service on Linux
  (`secret-tool` from libsecret). The secret goes through stdin or the native
  API, never the command line. If no keychain is available, k2n-sync stops and
  asks; `k2n-sync pair --file-token` explicitly opts into a private file.
- State lives in `k2n-sync` under the user config folder (`~/.config`,
  `~/Library/Application Support` or `%AppData%`): chosen folder, last uploaded
  SHA-256 and link state. Mode 0600 on Unix, owner-only ACL on Windows.
- Telemetry events carry only an event type, a technical error code, the app
  version, platform and architecture. Never paths, file or volume names,
  highlight content, the user name or the computer name.
- Revoke a device from your account on the site. On `401`, k2n-sync drops the
  local token and starts linking again.

## How detection works

- Looks at drives `A:` to `Z:` on Windows, `/Volumes` on macOS and
  `/run/media/$USER`, `/media`, `/media/$USER`, `/mnt` on Linux. A saved folder
  takes priority. MTP devices without a mounted path are not supported.
- Checks metadata every 5 seconds, waits until size and modification time are
  stable for 2 seconds, refuses links on the drive, in `documents` and on the
  file itself, and hashes the file as a stream. Files over 10,000,000 bytes are
  rejected.

## Code layout

| Path | What it holds |
| --- | --- |
| `cmd/k2n-sync` | Entry point: signals and exit code |
| `internal/cli` | Command line and wiring |
| `internal/agent` | Linking, sending, watching, updating |
| `internal/deviceapi` | Client for the device API |
| `internal/kindle` | Finding the drive and reading the file safely |
| `internal/state` | Private state file and the device token |
| `internal/keychain` | System credential stores |
| `internal/selfupdate` | Verified install with rollback |
| `internal/panel` | Local status page |
| `internal/devicetest` | Test fixtures: fake API and fake Kindle |

## Known limitations

- **Drives only.** The Kindle must show up as a drive (a folder with
  `documents`). Models that connect over MTP, as some recent ones do on macOS,
  are not supported yet.
- **No tray icon or autostart.** k2n-sync runs while its terminal window is
  open; the panel is a local web page.
- **One Kindle at a time.** With several connected, choose one with
  `--folder` or **Choose folder**.
- **Unsigned binaries.** macOS and Windows warn on first launch (see
  [Unsigned binaries](#unsigned-binaries)).
- **Highlights only.** It uploads `My Clippings.txt`; sending to Notion
  happens on the site.
- **Not yet tested** with a physical Kindle, on real macOS and Windows
  machines, or against the production server.
- English only.

## Protocol

The server API is versioned (v1) under `/api/device`, with the headers
`K2N-App-Version`, `K2N-Platform` (`macos`, `windows`, `linux`) and `K2N-Arch`.
Private routes use a Bearer token.

1. **Linking** (device code flow): `POST /pair/start` → show `userCode`, open
   `verifyUrl`, then `POST /pair/poll` every `interval` seconds until approved,
   denied or expired, slowing down on `429 slow_down`.
2. **Admission:** `POST /clippings` with `sha256` and `bytes` → `unchanged`,
   `processing` or `upload` with `importId` and `receivedParts`.
3. **Upload:** `PUT /clippings/{importId}/parts/{index}` in 524,288-byte
   parts, starting at `receivedParts`.
4. **Complete:** `POST /clippings/{importId}/complete` with
   `{"sha256": "<admission hash>"}`, repeated every second while `processing`.
   `source_incomplete` resumes the missing parts; `sha256_mismatch` rereads the
   file and starts over.
5. **Updates:** `GET /version` lists `platforms["GOOS-GOARCH"]` with `url`,
   `sha256` and `bytes`. The updater installs stable `X.Y.Z` versions only,
   downloads over HTTPS without the token, checks size and SHA-256, runs
   `version` on the new binary before and after the swap and keeps the old one
   as `<name>.previous` for rollback. Restart after updating.

Network errors and `5xx` back off exponentially with jitter (1 s, 2 s, 4 s…,
5 minutes at most). `Retry-After` is honored. `402` pauses for an hour,
`426` blocks uploads until updated.

## Build from source

Go 1.25 or later:

```sh
CGO_ENABLED=0 go build -trimpath -o k2n-sync ./cmd/k2n-sync
go vet ./...
go test ./...
go test -race ./...   # needs a C toolchain
```

Release builds stamp the version with
`-ldflags "-X github.com/IvanCCO/k2n-sync/internal/buildinfo.Version=X.Y.Z"`.
`scripts/build-release.sh X.Y.Z` builds all six targets into `dist/` with
`SHA256SUMS` and `version.json` (the `platforms` block for the server's
`/api/device/version`).

## Releasing

Push a tag `vX.Y.Z`. The [Release workflow](.github/workflows/release.yml)
runs the tests, builds the six binaries, attests them and publishes the
GitHub release with `SHA256SUMS` and `version.json`. Running the workflow by
hand only builds and keeps the files as workflow artifacts.

## Contributing

Bug reports, fixes and support for more systems and Kindle models are
welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull
request, and use the issue forms to report problems.

## Security

See [SECURITY.md](SECURITY.md).

## License

[Apache License 2.0](LICENSE).

Kindle is a trademark of Amazon.com, Inc. or its affiliates. Notion is a
trademark of Notion Labs, Inc. This project is not affiliated with or
endorsed by either.
