# Security

## Your session cookie is a password

`__Host-instinct_session` gives full access to your Instinct account. **Never paste it into an issue,
pull request, chat, or log.** If you think it leaked, sign out of Instinct everywhere (or change how you
sign in) to invalidate it.

When reporting bugs, redact cookies, `Authorization` headers and ticket values.

## Reporting a vulnerability

If you find a security problem in this project (for example, the app sending your session somewhere
other than `api.instinct.com`, or unsafe rendering of messages), please open a GitHub security
advisory on this repository ("Security" tab → "Report a vulnerability") instead of a public issue.

Problems in Instinct's own service should be reported to Instinct, not here.
