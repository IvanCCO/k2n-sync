# Contributing to k2n-sync

Thanks for helping. Bug reports, fixes, tests, docs and support for more
systems and Kindle models are all welcome.

## Reporting a problem

- **Bugs:** open an issue with the **Bug report** form. Include the version
  (`k2n-sync version`), the system and the Kindle model.
- **Ideas:** use the **Feature request** form. For anything larger than a
  small fix, open an issue before writing code so we can agree on the approach.
- **Security:** never in a public issue. Use
  [a private report](https://github.com/IvanCCO/k2n-sync/security/advisories/new);
  see [SECURITY.md](SECURITY.md).
- **Account, plan or Notion questions** belong to the
  [Kindle2Notion site](https://www.kindletwonotion.com), not to this app.

Never post a device token (`k2n_dev_…`), highlight text, personal paths or an
e-mail address in an issue, a log or a pull request.

## Development setup

You need Go 1.26 or later (the module pins a newer toolchain, which `go`
downloads by itself). No Kindle and no account are needed to run the tests:
`internal/devicetest` provides a fake device API and a fake Kindle drive.

```sh
git clone https://github.com/IvanCCO/k2n-sync
cd k2n-sync
go build -o k2n-sync ./cmd/k2n-sync
go test ./...
```

To try the app by hand without a Kindle, create a folder with
`documents/My Clippings.txt` and point to it with `--folder`. Point
`--base-url` at a local server (`http://localhost:…`) to avoid the
production service.

The code layout is described in the [README](README.md#code-layout).

## Before opening a pull request

Run the same checks as CI:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
go test -race ./...                              # needs a C toolchain
GOOS=windows go vet ./... && GOOS=darwin CGO_ENABLED=0 go vet ./...
```

Then:

- Keep each pull request to one topic. Put pure moves or renames and
  behavior changes in separate commits.
- Add or update tests for the behavior you change.
- Update the README when commands, flags or behavior change.
- Write commit messages as `type(scope): summary` (`fix`, `feat`, `refactor`,
  `test`, `docs`, `chore`), in the imperative.

## Project rules

- **Dependencies:** the standard library, Cobra, `fyne.io/systray`,
  `godbus/dbus` and `golang.org/x/sys`. Adding a dependency needs an issue
  first: it ships inside a binary that holds the user's token.
- **Cross-platform:** every package must build with `CGO_ENABLED=0` for
  macOS, Linux and Windows on amd64 and arm64. Only macOS releases use cgo,
  for the menu bar icon; code behind `darwin && cgo` needs a `!cgo` fallback.
- **Desktop integration** is per user and never needs administrator rights.
  Tray, notifications and autostart cannot be exercised by `go test`: describe
  in the pull request how you tried them, and on which system.
- **Privacy:** never log or send paths, file or volume names, highlight
  content, the OS user name or the computer name. Telemetry is an event type
  plus a technical error code.
- **Security:** the token goes only to the configured origin; API calls never
  follow redirects; updates are installed only after the size and SHA-256
  match the manifest.
- **Protocol:** the server is not part of this repository. Changes to routes,
  headers or status codes need the maintainer, who updates the server first.
- **Text:** user-facing text is English.

## Review

CI must pass on all three systems, and the maintainer reviews every pull
request. Small, focused changes are reviewed fastest.

## License

By contributing you agree that your contribution is licensed under the
[Apache License 2.0](LICENSE), like the rest of the project.
