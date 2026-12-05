# Security policy

## Supported versions

Only the latest tagged release receives fixes. The project is a local desktop
tool; there is no hosted service.

## Reporting a vulnerability

Do not open a public issue. Use GitHub private vulnerability reporting:
open the repository Security tab, choose "Report a vulnerability", and include
the affected version, a reproduction and the impact.

Expect an initial reply within seven days. Please give reasonable time for a
fix before public disclosure.

## Secrets

No secrets are stored in the repository. Runtime credentials are read from
environment variables or from files outside the repository:

- `GMAIL_APP_PASSWORD` or the file configured by `password_file`;
- `OPENCODE_API_KEY` or the file configured by `llm.api_key_file`.

`config.json`, `credentials/`, databases, logs and generated output are
ignored by git. The CI workflows use only the short-lived `GITHUB_TOKEN`; no
repository secrets are required. If a workflow ever needs a secret, it must be
stored as an Actions secret, granted to the narrowest job, and never printed.

The secret scan in CI (gitleaks) checks the reachable git history on every
push and pull request. A finding fails the quality gate.

## Supply chain

Third-party actions are pinned to full commit SHAs and updated by Dependabot.
Scanner versions are pinned. Jobs run with read-only permissions unless they
publish a release or upload SARIF. The release job receives `contents: write`
for the duration of that job only.
