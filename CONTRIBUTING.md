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

`main` is protected: every change, including the maintainer's, arrives through a pull request, and it
merges only when all four CI jobs pass (`test` on macOS and Windows, `smoke` on Windows and Linux). A
first-time contributor's CI waits until a maintainer has read the diff and approved the run.

Every PR goes through the checklist in `.claude/skills/review-pr/SKILL.md` (security read, CI, tests,
trying the feature). Maintainers run it with Claude Code: `/review-pr <number>`. New behaviour needs a
test. PRs touching the files in `.github/CODEOWNERS` need the maintainer's approval.

## Releases

Only the maintainer releases. Push a tag like `v1.0.1` on `main`. The **Release** workflow builds macOS,
Windows and Linux packages and attaches them to a draft GitHub release. Before publishing the draft,
download the macOS build, check it reports the new version and that `SHA256SUMS.txt` matches, then
publish it with short notes.
