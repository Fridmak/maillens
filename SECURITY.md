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

No secrets are stored in the repository. Gmail app passwords and model API
keys are sealed before they reach SQLite and live in the `secrets` table of
`secrets.db`, keyed by `(namespace, id)`. `config.json` contains neither a
secret value nor a path to one for a new installation. The environment
variables `GMAIL_APP_PASSWORD` and `llm.providers[].api_key_env` remain
supported for single-machine setups, but they are outside the encrypted store.

### Threat model

The encrypted store protects against:

- a copy of `secrets.db` alone, for example from a backup, a sync folder or a
  support bundle;
- another local user account reading the file;
- an offline disk or backup copy that does not include the platform key;
- accidentally committing or sharing the database file.

It does **not** protect against:

- a process running as the same unlocked user, which can ask the platform key
  API to decrypt the value or read it from MailLens memory;
- malware, a keylogger, a debugger or a screen recorder in that session;
- an administrator or root account that can impersonate the user;
- a full copy of the data directory on Linux, where `secrets.key` sits next to
  the database (see the Linux limitation below);
- a backup that includes both the database and the platform key material.

The key is bound to the platform, not to the database:

- **Windows** uses DPAPI in the current user scope
  (`CryptProtectData`/`CryptUnprotectData` with
  `CRYPTPROTECT_UI_FORBIDDEN` and a fixed MailLens entropy value). No key file
  is written. Moving `secrets.db` to another Windows user or machine makes the
  values unreadable.
- **Android** uses AES-256-GCM in the Android Keystore through the Java class
  `AndroidSecretCipher`, alias `maillens-secrets-v1`, without user
  authentication so background runs can open the database while the screen is
  off. The key is non-exportable and a data-directory copy cannot be decrypted
  on another device. Starting Android without an injected cipher is an explicit
  `external cipher required` error, never a plaintext fallback.
- **Linux** uses AES-256-GCM with a random 32-byte key in
  `dataDir/secrets.key`, created with mode 0600. This protects a copy of
  `secrets.db` without the key file, but **not** a full copy of the data
  directory: an attacker who has both files can decrypt everything. A
  libsecret/TPM-backed key is a separate step. A missing key file while
  encrypted rows already exist is an explicit error; the key is never silently
  regenerated. A key file of the wrong length is also an error.

Ciphertext format: one version byte followed by the platform payload. Windows
stores a DPAPI blob. Linux and the test box store `version(1) || nonce(12) ||
ciphertext+tag`; the Android Java class uses the same layout internally. Every
`Seal` call takes a fresh nonce, and every value is encrypted separately.

### Migration from plaintext

An older installation may have `credentials/gmail-<id>.password`, an
`llm_keys` table with plaintext values, or `llm.providers[].api_key_file`.
At startup, after the keystore is open and before any account starts:

1. each old value is read once, sealed and written to `secrets`;
2. the old table is dropped, the WAL is checkpointed and the database is
   vacuumed, so the plaintext pages do not remain;
3. the legacy reference is cleared from `config.json`;
4. a password file inside the data directory is deleted; a file outside it is
   left in place because the user chose that location, but MailLens stops
   reading it.

A missing or empty legacy file is not fatal: there is nothing to import, so the
reference is cleared and startup continues. The runtime then uses the
environment (if set) or reports that the secret is not configured. Only a
failure to read an existing non-empty file is fatal.

`APIKeyEnv` is not touched: an environment variable is not on disk. When it is
set, `api_key_file` is not imported at all, because writing the file value into
the keystore would make the keystore override the environment. The file
reference is cleared and the environment stays the active source. If a value
cannot be read or sealed, startup fails instead of leaving a new plaintext
copy.

### Key loss and recovery

A decrypt failure fails closed: MailLens does not erase the row, does not
regenerate the platform key and never substitutes plaintext. The settings page
and `GET /api/settings` show `secret_problem` with the text "не удалось
расшифровать секрет, введите пароль или ключ заново"; the self-check shows the
same in the `Пароль` or `Ключ API` row. Enter the Gmail app password or the API
key again in the settings page to replace the unreadable value.

If the platform key itself is gone (the Windows profile was reset, the Android
Keystore alias was deleted, or `secrets.key` was lost), the old ciphertext
cannot be recovered. Re-entering the secrets is the only recovery. Deleting
`secrets.db` is safe only when the user is ready to enter every password and
key again.

`config.json`, `credentials/`, `secrets.db`, `secrets.key`, `llm-quota.json`,
databases, logs and generated output are ignored by git.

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
