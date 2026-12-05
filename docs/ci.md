# CI/CD

The pipeline uses GitHub Actions only: no external registrations, no paid
services, no Docker registry and no servers. The repository is private and the
workflows run on GitHub-hosted runners.

## Workflows

| File | Trigger | Purpose |
|---|---|---|
| `.github/workflows/ci.yml` | push and pull request to `main`, `develop` and the short-lived `mobile` branch, manual dispatch, reusable call | Checks, tests, security scans, quality gate and server binaries |
| `.github/workflows/android.yml` | push and pull request touching `mobile/**` or `scripts/android/**`, manual dispatch, reusable call | arm64 debug APK on branches, signed release APK on tags |
| `.github/workflows/release.yml` | push of a `v*` tag on `main` | Runs `ci.yml` and `android.yml`, then publishes a GitHub Release |
| `.github/dependabot.yml` | weekly | Updates pinned actions and Go modules |

`ci.yml` and `android.yml` are reusable. A tag runs exactly the same gates as a
pull request because `release.yml` calls `ci.yml` instead of duplicating it.

## Release model

- `main` is the stable line. Only reviewed code from `develop` lands there.
- `develop` is the integration line. Feature branches, including `mobile`, merge
  into it after CI is green.
- `mobile` is short-lived: once the Android app is verified, merge it into
  `develop`, then `develop` into `main`; the branch can be deleted afterwards.
- A release is a signed annotated tag on `main`:

  ```bash
  git tag -a v1.0.0 -m "MailLens 1.0.0"
  git push origin v1.0.0
  ```

  The tag push starts `release.yml`. The workflow verifies that the tag commit
  is an ancestor of `origin/main`, so a tag on `develop` or a feature branch
  cannot publish a release.
- `versionName` for the Android APK comes from the tag (`v1.0.0` becomes
  `1.0.0`), and `versionCode` comes from the workflow run number, so every
  release has a higher version than the previous one.
- Tag builds are signed with the permanent Android release keystore from
  GitHub Secrets. Branch builds stay debug-signed and are never attached to a
  release. The first switch from a debug-signed install to the release key
  requires one uninstall; later releases update in place because the key and
  `applicationId` stay the same.
- The desktop binaries and the signed APK are attached to the GitHub Release
  together with a combined `SHA256SUMS`.

## Stages

| Stage | Job | Tool | Gate |
|---|---|---|---|
| 1. Fast checks | `checks` | gofmt, go vet, go mod tidy, action pin check, YAML parse, actionlint | Must pass |
| 2. Tests | `test` | `go test -race -covermode=atomic -coverprofile` | All tests pass |
| 3. Security | `security` | staticcheck, gosec, govulncheck, gitleaks | staticcheck must pass; other findings go to the gate |
| 4. Quality gate | `quality` | `scripts/ci/quality.py` on downloaded artifacts | Thresholds below |
| 5. Build | `build` | `scripts/ci/build.sh` | Four binaries and SHA256SUMS |
| 5. Android | `android.yml` | gomobile, Android SDK/NDK, Gradle | Debug APK on branches, signed release APK on tags |
| 6. Release | `release` | `gh release` with `GITHUB_TOKEN` | Tagged release with assets |

### Thresholds

The quality gate fails when any of these is true:

- the test or security job did not finish successfully;
- the test summary is missing, contains zero tests, or reports a failure;
- coverage is below 80 percent of statements;
- gosec reports a high or critical finding;
- govulncheck reports any vulnerability;
- gitleaks reports any secret.

The gate fails closed: missing artifacts, malformed SARIF, an unexpected
govulncheck exit code, or an exit code that contradicts the parsed findings are
all failures. There is no hardcoded pass and no `continue-on-error`.

## Supply chain

- Every third-party action is pinned to a full 40 character commit SHA with a
  `# vX.Y.Z` comment. `scripts/ci/check-actions.py` enforces this on every run.
- Tool binaries are installed with `go install ...@version`. The Go checksum
  database verifies the module content, so the tool matches the published
  release source.
- `permissions` is `contents: read` by default. The security job adds
  `security-events: write` only for the optional SARIF upload, and the release
  job adds `contents: write` only for publishing.
- Every checkout uses `persist-credentials: false`.
- Every job that runs steps has `timeout-minutes`, and every workflow has
  `concurrency`.
- `actions/setup-go` caches the Go module and build cache with `go.sum` as the
  dependency key.
- No repository secrets are used. `GITHUB_TOKEN` is minted per job and expires
  with the run.

## Local parity

Run the fast checks:

```bash
bash scripts/ci/check.sh
```

Add tests, or enable actionlint after installing it:

```bash
bash scripts/ci/check.sh --with-tests
go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
bash scripts/ci/check.sh --with-actionlint
```

The YAML parse needs PyYAML (`python -m pip install pyyaml`). When PyYAML is
missing, the script prints a warning and skips that check; actionlint still
validates workflows in CI.

Run the scanners locally:

```bash
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
go install github.com/zricethezav/gitleaks/v8@v8.30.1

staticcheck ./...
gosec -no-fail -fmt sarif -out gosec.sarif ./...
govulncheck ./...
gitleaks git --redact .
```

Build the release binaries and verify reproducibility:

```bash
bash scripts/ci/build.sh
cp dist/SHA256SUMS /tmp/SHA256SUMS.first
bash scripts/ci/build.sh
diff /tmp/SHA256SUMS.first dist/SHA256SUMS
```

The build uses `-trimpath`, `-buildvcs=false` and an empty build ID. The build
date comes from the commit timestamp, not the wall clock, so rebuilding the
same commit produces identical bytes.

## Artifacts

| Artifact | Contents | Retention |
|---|---|---|
| `test-results` | coverage profile, raw `go test -json` stream, JUnit XML, summary JSON | 14 days |
| `security-results` | staticcheck log, gosec SARIF, govulncheck JSON and exit code, gitleaks SARIF | 14 days |
| `binaries` | Linux and Windows amd64/arm64 binaries, `SHA256SUMS` | 14 days |
| `android-apk` | `maillens-debug.apk` and its checksum, when the Android project exists | 14 days |

The release job downloads `binaries` and `android-apk` from the same run,
writes a combined `SHA256SUMS` and attaches the files to the GitHub Release.

## Android

The workflow checks for `mobile/android/app/build.gradle.kts`:

- when the file is absent, the job stays green, writes a note to the step
  summary and uploads no APK;
- on branch pushes it installs JDK 17, the Android SDK, NDK 27.2.12479018 and
  gomobile, builds the arm64 AAR and runs `./gradlew assembleDebug`;
- when called from `release.yml` with `release: true`, it decodes the release
  keystore from secrets and runs `./gradlew assembleRelease`.

`release.yml` passes the tag as `versionName` and the run number as
`versionCode`. The signed APK is uploaded as `maillens-release.apk`, attached to
the GitHub Release and covered by `SHA256SUMS`. It is arm64 only and is not
intended for Google Play.

## Android signing

The permanent release key is stored outside the repository. The workflow uses
four repository secrets:

| Secret | Content |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | base64 of the PKCS12 keystore |
| `ANDROID_KEYSTORE_PASSWORD` | keystore password |
| `ANDROID_KEY_ALIAS` | key alias, `maillens` |
| `ANDROID_KEY_PASSWORD` | key password |

The tag build decodes the keystore to a temporary file, sets
`ANDROID_KEYSTORE_PATH`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`,
`ANDROID_KEY_PASSWORD` and `MAILLENS_REQUIRE_RELEASE_SIGNING=true`, then runs
`assembleRelease`. Gradle fails instead of producing an unsigned APK if the
signing values are missing.

Keep the keystore and its password backed up. Losing them makes future updates
impossible for an already installed app. The first transition from a
debug-signed APK to the release key requires one uninstall; after that, updates
install over the previous release because the key and `applicationId` match and
`versionCode` increases.

## Permissions

| Job | `contents` | `security-events` |
|---|---|---|
| `checks`, `test`, `quality`, `build` | read | none |
| `security` | read | write, used only when `ENABLE_CODE_SCANNING` is true |
| `release` | write | none |
| called CI workflow from `release` | read | write for the optional upload |

Set the repository variable `ENABLE_CODE_SCANNING=true` only after enabling
GitHub Code Security for the repository.

## Known limitations

- **Code scanning on a private repository.** SARIF upload to the Security tab
  requires GitHub Code Security (formerly part of GitHub Advanced Security).
  The workflows always upload SARIF as an artifact and the quality gate always
  parses it. The `upload-sarif` step is off by default and is enabled only with
  the `ENABLE_CODE_SCANNING` repository variable, so the pipeline never depends
  on a paid feature.
- **actionlint is installed at run time.** It is pinned by version, not by SHA,
  because it is a Go tool rather than an action. The Go checksum database
  verifies its module.
- **gitleaks scans the reachable git history**, not only the working tree. A
  secret that was committed earlier and later removed still fails the gate.
- **Android signing is permanent.** Branch APKs are debug-signed and are not
  release artifacts. Tag APKs use the release keystore from GitHub Secrets. If
  the keystore is lost, an installed app cannot be updated; back it up outside
  the repository. The first switch from a debug-signed install requires one
  uninstall.
- **The Windows binaries are cross-compiled and not executed in CI.** Linux
  tests exercise the same Go code, but Windows-only features (toasts, Startup
  shortcut) are not covered by the workflow.
- **`go test -race` needs cgo.** The Linux runner has a C toolchain, so race
  detection runs there. On a local Windows machine with `CGO_ENABLED=0` the
  race run is not available; use the Linux scripts or a container.
- **The release has no manual dispatch.** A manual run would check out the
  branch tip instead of the tag, so assets could silently differ from the tag.
  Re-run the failed tag workflow from the Actions tab instead: the tag ref is
  preserved.
- **No Docker images and no external deployment.** Deployment means a GitHub
  Release with binaries and checksums. There are no servers to update.
