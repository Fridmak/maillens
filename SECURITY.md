# Security policy

## Supported versions

Only the latest tagged release receives fixes. The project is a local desktop
tool and an Android app; there is no hosted service.

## Reporting a vulnerability

Do not open a public issue. Use GitHub private vulnerability reporting: open
the repository Security tab, choose "Report a vulnerability", and include the
affected version, a reproduction and the impact.

Expect an initial reply within seven days. Please give reasonable time for a
fix before public disclosure.

## Secrets at runtime

No secrets are stored in the repository. Runtime credentials are read from
the local key store, environment variables or legacy files:

- `GMAIL_APP_PASSWORD` or the file configured by `password_file`;
- model keys from the local SQLite table `llm_keys` in `secrets.db`, then from
  `llm.api_key_env`, then from the legacy `llm.api_key_file`.

`secrets.db` is created with mode 0600. It stores values as plain text: the
file mode is the protection, and OS-level encryption (DPAPI on Windows,
Android Keystore) is future work. `config.json`, `credentials/`, `secrets.db`,
`llm-quota.json`, databases, logs and generated output are ignored by git.

## Secrets in CI

The release build needs a permanent Android signing key, so the repository has
exactly four Actions secrets:

| Secret | Content |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | base64 of the PKCS12 release keystore |
| `ANDROID_KEYSTORE_PASSWORD` | keystore password |
| `ANDROID_KEY_ALIAS` | key alias, `maillens` |
| `ANDROID_KEY_PASSWORD` | key password |

They are used by the Android workflow only, only when the release workflow
calls it with `release: true`, and they are passed by name: the release
workflow does not use `secrets: inherit`. A debug build on a branch or a pull
request receives empty values instead of the release key.

`GITHUB_TOKEN` is minted per job and expires with the run. It is read-only
except in the release job, which gets `contents: write` and sees the token only
on the steps that read or write the release. The checkout token is not
persisted (`persist-credentials: false`).

Keep the keystore and its password backed up outside the repository. Losing
them makes updates impossible for an already installed app.

## Secret scanning

`gitleaks` scans the reachable git history on every push, every pull request and
on the weekly schedule. Any finding fails the quality gate.

`.gitleaks.toml` allowlists the exact fake credentials that the tests and the
documentation contain (`sk-1234567890abcdefghij`, `sk-1...ghij`,
`sk-a...9f2c`, `sk-test`). No file or directory is exempt, so a real key
committed to a test file is still reported.

## Supply chain

- Third-party actions are pinned to full commit SHAs and updated by Dependabot,
  which also tracks the Go modules and the Gradle project.
- Scanner versions are pinned; `go install ...@version` is verified by the Go
  checksum database.
- Jobs run with read-only permissions unless they publish a release or upload
  SARIF. The release job receives `contents: write` for the duration of that job
  only.
- Release tags are immutable. The release workflow rejects a tag that was
  moved and binds a published release to the commit it was built from
  (`commit.txt`).
- Every release ships `SHA256SUMS`, so a downloaded binary or APK can be
  verified with `sha256sum -c SHA256SUMS`.
- The Android APK is signed with the permanent release key, and CI verifies the
  certificate fingerprint before the asset is published. The Windows and Linux
  binaries are not code-signed, so Windows SmartScreen may warn on first run;
  verify them against `SHA256SUMS` instead.
