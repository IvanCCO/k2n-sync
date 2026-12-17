# k2n-sync — agent instructions

Desktop companion for Kindle2Notion, written in Go. It finds a Kindle mounted
over USB, reads only `documents/My Clippings.txt` and uploads it through the
v1 device API described in [README.md](README.md#protocol).

## Go development

Before any Go coding, review, debugging, troubleshooting, or setup task, load the `samber/cc-skills-golang@golang-how-to` skill first — it routes to whichever other Go skills the task needs.

The skills live in [.agents/skills](.agents/skills) (installed with
`npx skills add https://github.com/samber/cc-skills-golang`, pinned in
[skills-lock.json](skills-lock.json); Claude Code reads the same folder
through `.claude/skills`). The orchestrator is
[golang-how-to](.agents/skills/golang-how-to/SKILL.md). Skills used most here:

| Task | Skill |
| --- | --- |
| Layout, packages, `cmd/` and `internal/` | [golang-project-layout](.agents/skills/golang-project-layout/SKILL.md) |
| Restructuring existing code | [golang-refactoring](.agents/skills/golang-refactoring/SKILL.md) |
| CLI flags, exit codes, stdout/stderr | [golang-cli](.agents/skills/golang-cli/SKILL.md) |
| Style and naming | [golang-code-style](.agents/skills/golang-code-style/SKILL.md), [golang-naming](.agents/skills/golang-naming/SKILL.md) |
| Errors | [golang-error-handling](.agents/skills/golang-error-handling/SKILL.md) |
| Goroutines, cancellation | [golang-concurrency](.agents/skills/golang-concurrency/SKILL.md), [golang-context](.agents/skills/golang-context/SKILL.md) |
| Files, network, secrets, updates | [golang-security](.agents/skills/golang-security/SKILL.md), [golang-safety](.agents/skills/golang-safety/SKILL.md) |
| Tests | [golang-testing](.agents/skills/golang-testing/SKILL.md) |
| CI and releases | [golang-continuous-integration](.agents/skills/golang-continuous-integration/SKILL.md) |

Skills about libraries this project does not use (Cobra, Viper, samber/*,
uber/fx, wire, gRPC, GraphQL, Swagger, testify) are reference only.

## Project rules

- Dependencies: the standard library plus Cobra (`spf13/cobra`, which brings
  `spf13/pflag` and `inconshreveable/mousetrap`) for the command line. Adding
  any other is a decision for the maintainer: every dependency ships inside a
  binary that holds the user's device token.
- `cobra.MousetrapHelpText` stays empty so a double click on Windows opens
  the panel instead of a "use the terminal" message.
- Binaries are built with `CGO_ENABLED=0` for six targets
  (darwin, linux, windows × amd64, arm64). Keep every package cross-compilable.
- The app is untrusted by the server, and the server is trusted only over
  HTTPS. Never send the token anywhere but the configured origin, never follow
  redirects on API calls, verify size and SHA-256 before installing an update.
- Never log or send paths, file or volume names, highlight content, the OS
  user name or the computer name. Telemetry is event type plus error code.
- Keep the device API contract in sync with the server. A change to a route,
  header or status code needs a matching server change first.
- User-facing text is English.

## Checks

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
go test -race ./...
GOOS=windows go vet ./... && GOOS=darwin go vet ./...
```

Release: push a tag `vX.Y.Z`; see [README.md](README.md#releasing).
