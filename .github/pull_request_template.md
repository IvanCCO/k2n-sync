## What and why

<!-- What this changes and the problem it solves. Link the issue: "Fixes #123". -->

## How it was tested

<!-- Commands run, and on which system. Say what was not tested (for example: no physical Kindle, no Windows). -->

## Checklist

- [ ] `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass
- [ ] One topic per pull request; structural and behavior changes in separate commits
- [ ] No new dependency (or it was agreed in an issue first)
- [ ] Nothing new is logged or sent that could identify the user: no paths, file or volume names, highlight text, user or computer name
- [ ] The device API is used as documented in the README (changes to the protocol need the maintainer, since the server is not in this repository)
- [ ] README updated if commands, flags or behavior changed
