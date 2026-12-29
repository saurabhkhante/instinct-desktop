# Contributing

Thanks for helping. A few ground rules:

- **No secrets.** Never include cookies, tokens, tickets or real chat content in issues, PRs, tests or
  logs. Tests use the fake server in `desktop/app_test.go`.
- **Keep it unofficial and respectful.** Don't add anything that hides what the client is, hammers the
  API, scrapes other people's data, or works around Instinct's access controls.
- **Small PRs** with a clear description are easiest to review.

## Development

```bash
cd desktop
wails dev                 # live-reloading app
go test -race ./...       # unit + fake-server tests (no network)
go vet ./... && GOOS=windows go vet ./... && GOOS=linux go vet .
```

Optional checks against the real API with your own account (read-only, never sends a message):

```bash
INSTINCT_LIVE=1 INSTINCT_COOKIE='<your session value>' go test -run LiveSmoke -v
```

`TestLiveSend` sends one real message; only run it if you mean to.

## Reviews

Every PR goes through the checklist in `.claude/skills/review-pr/SKILL.md` (security read, CI, tests,
trying the feature). Maintainers run it with Claude Code: `/review-pr <number>`. New behaviour needs a
test. PRs touching the files in `.github/CODEOWNERS` need the maintainer's approval.

## Releases

Push a tag like `v1.0.1`. The **Release** workflow builds macOS, Windows and Linux packages and attaches
them to a draft GitHub release. Review the draft, then publish it.
