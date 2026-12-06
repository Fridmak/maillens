# CI/CD

The pipeline uses GitHub Actions only: no external registrations, no paid
services, no Docker registry and no servers. The repository is public
(`Fridmak/maillens`) and the workflows run on GitHub-hosted runners.

## Workflows

| File | Trigger | Purpose |
|---|---|---|
| `.github/workflows/ci.yml` | push and pull request to `main`, `develop` and `mobile`, weekly schedule on `main`, manual dispatch, reusable call | Fast checks, tests, Linux and Windows security scans, quality gate, server binaries |
| `.github/workflows/android.yml` | push and pull request touching `mobile/**`, `scripts/android/**` or the workflow itself, on `main`, `develop` and `mobile`, manual dispatch, reusable call | Debug arm64 APK on branches, signed release APK when called with `release: true` |
| `.github/workflows/release.yml` | push of a `vMAJOR.MINOR.PATCH` tag | Preflight, `ci.yml`, `android.yml`, then a GitHub Release |
| `.github/dependabot.yml` | weekly | Pinned actions, Go modules and the Gradle dependencies of `mobile/android` |

`ci.yml` and `android.yml` are reusable. A tag runs exactly the same gates as a
pull request because `release.yml` calls `ci.yml` instead of duplicating it.

The scheduled run is a supply-chain sweep: pinned actions, the module graph and
the scanner findings age even when nothing is pushed.

## Release process

`main` is the stable line, `develop` is the integration line and `mobile` is a
short-lived branch for the Android app. A release is one commit on `main`, one
annotated tag and one GitHub Release.

1. Merge the release commit into `main` and wait for the push run of `ci.yml`
   to be green. A release without a green push run is rejected locally.
2. Run the local preflight, which repeats the CI gates and adds the release
   checks:

   ```bash
   bash scripts/ci/preflight.sh
   ```

3. Create and push the tag with one command. It re-runs the preflight, creates
   an annotated tag and pushes that single ref once:

   ```bash
   bash scripts/ci/tag-release.sh v1.0.7
   ```

   The tag push starts `release.yml`. Never create the tag by hand and never
   push it with `--force`.

4. The workflow refuses the tag unless all of these hold:
   - the tag matches `vMAJOR.MINOR.PATCH` with minor and patch below 100;
   - the push created the tag (`github.event.created` is true and
     `github.event.forced` is false), so a moved tag is rejected;
   - `git cat-file -t refs/tags/<tag>` is `tag`, so the tag is annotated;
   - `git rev-parse <tag>^{commit}` equals `GITHUB_SHA`;
   - the compare API reports `behind` or `identical` for `main...<sha>`, so the
     commit is on `main`;
   - an existing release for the tag, if any, carries the same `commit.txt`.
5. `ci.yml` and `android.yml` run, then the release job collects the assets,
   checks the embedded version, repeats the tag and release checks, uploads the
   assets to a **draft** and only then publishes it with
   `gh release edit --draft=false`. A failure halfway leaves a draft that the
   next attempt updates, never a half-published release.

### A release tag is immutable

Moving a tag is what broke the earlier releases: the tag was re-pointed at a
newer commit, and every run for the old commit failed because the tag no longer
resolved to it. Do not delete, move or force-push a release tag. A published
release is bound to its commit: the release assets contain `commit.txt`, and
both the preflight and the publishing step reject a release whose `commit.txt`
differs from the commit being built. A wrong or broken release is fixed by the
next patch version.

Repository rulesets cannot be configured from the workflows; see
[Repository settings](#repository-settings) for the ones that must exist.

### versionCode

`versionCode` is derived from the tag, not from `github.run_number`, so it is
stable across re-runs:

```text
versionCode = major * 10000 + minor * 100 + patch
```

`v1.0.7` becomes `10007`, minor and patch are limited to 99 so the formula stays
unambiguous, and the result must not exceed the Android maximum of 2100000000.
Earlier releases used the run number (`v1.0.6` was `17`), so the first
tag-derived value is larger and an installed app updates in place.

### Release assets

Everything is flat in `dist/`, so a user can download all assets into one
directory and run `sha256sum -c SHA256SUMS`:

```text
maillens_linux_amd64
maillens_linux_arm64
maillens_windows_amd64.exe
maillens_windows_arm64.exe
maillens-release.apk
commit.txt
SHA256SUMS
```

- `SHA256SUMS` contains bare file names without a `dist/` prefix.
- It never lists itself and there is no separate checksum file for the APK, so
  `sha256sum -c` cannot fail on a checksum of a checksum.
- `commit.txt` is the full SHA the release was built from.

Before the upload, the release job checks that `maillens_linux_amd64 --version`
reports the tag and the 12 character commit, that the other three binaries
embed the same tag and commit, and that every file matches `SHA256SUMS`. Right
before `gh release edit --draft=false` the tag is resolved again to prove it
still points at `GITHUB_SHA`.

## Stages

| Stage | Job | Tool | Gate |
|---|---|---|---|
| 0. Preflight | `preflight` (release) | `git`, compare API, `scripts/ci/release-guard.sh` | Tag format, immutable annotated tag, on `main`, no release for another commit |
| 1. Fast checks | `checks` | gofmt, go vet, go mod tidy, action pin check, YAML parse, actionlint | Must pass |
| 2. Tests | `test` | `go test -race -covermode=atomic -coverprofile` | All tests pass |
| 3. Security (Linux) | `security` | staticcheck, gosec, govulncheck, gitleaks | staticcheck must pass; other findings go to the gate |
| 4. Security (Windows) | `security-windows` | go vet, staticcheck, `gosec -severity high -confidence medium` | Every high severity finding fails the job |
| 5. Quality gate | `quality` | `scripts/ci/quality.py` on downloaded artifacts | Thresholds below |
| 6. Build | `build` | `scripts/ci/build.sh` | Four binaries and a self-consistent `SHA256SUMS` |
| 7. Android | `android.yml` | gomobile, Android SDK/NDK, Gradle, apksigner, aapt2 | Debug APK on branches, verified signed release APK on tags |
| 8. Release | `release` | `gh release` with a scoped token | Draft, upload, publish |

### Thresholds

The quality gate fails when any of these is true:

- the test job, the Linux security job or the Windows security job did not
  finish successfully;
- the test summary is missing, contains zero tests, or reports a failure;
- coverage is below 80 percent of statements;
- gosec reports a high or critical finding, on either platform;
- govulncheck reports any vulnerability;
- gitleaks reports any secret.

The gate fails closed: missing artifacts, malformed SARIF, an unexpected
govulncheck exit code, or an exit code that contradicts the parsed findings are
all failures. There is no hardcoded pass and no `continue-on-error`. If the
checkout in the quality job fails, a dedicated step fails first and says so,
instead of letting the `if: always()` steps report a confusing threshold error.

### Why the Windows job exists

`gosec` and `staticcheck` on `ubuntu-latest` analyze the Linux build, so a file
behind `//go:build windows` is never compiled or scanned. That is where the
Win32 code lives: window focus, the registry protocol handler, console detach
and autostart. A Linux-only run reported a clean result while `gosec` on Windows
found G115 and G204 in `cmd/maillens/focus_windows.go`.

The `security-windows` job runs on `windows-latest` with the native `GOOS`, so
that code is analyzed and compiled. Its `gosec` step has no `-no-fail` and is
limited to high severity findings with at least medium confidence, so a HIGH
finding fails the job, blocks the quality gate and blocks the release. The
confidence floor is `medium` because G115 (integer overflow, here
`size := uint32(len(buf))`) is reported as HIGH severity with MEDIUM
confidence: `-confidence high` would drop exactly the finding the job exists
for.

## Supply chain

- Every third-party action is pinned to a full 40 character commit SHA with a
  `# vX.Y.Z` comment. `scripts/ci/check-actions.py` enforces this on every run.
- Tool binaries are installed with `go install ...@version`. The Go checksum
  database verifies the module content, so the tool matches the published
  release source.
- `permissions` is `contents: read` by default. The Linux security job adds
  `security-events: write` only for the optional SARIF upload, and the release
  job adds `contents: write` only for publishing.
- Every checkout sets `persist-credentials: false`, so the checkout token is
  not left in `.git/config`. The release job receives `GH_TOKEN` only on the
  steps that read or write a release, not at job level.
- `mapfile`, `xargs -r` and `find -printf` are GNU tools; the workflows run on
  `ubuntu-latest`, the local scripts on Git Bash or Linux.
- Every job that runs steps has `timeout-minutes`, and every workflow has
  `concurrency`. A tag run is never cancelled by a newer push
  (`cancel-in-progress` is true only for branches).

### Secrets

| Secret | Used by | Content |
|---|---|---|
| `ANDROID_KEYSTORE_BASE64` | `android.yml`, release builds only | base64 of the PKCS12 keystore |
| `ANDROID_KEYSTORE_PASSWORD` | `android.yml`, release builds only | keystore password |
| `ANDROID_KEY_ALIAS` | `android.yml`, release builds only | key alias, `maillens` |
| `ANDROID_KEY_PASSWORD` | `android.yml`, release builds only | key password |

These four are the only repository secrets. `release.yml` passes them to the
Android workflow by name; there is no `secrets: inherit`, so a secret added
later is not forwarded by accident. A debug build receives empty values, so it
cannot pick up the release key.

`GITHUB_TOKEN` is minted per job and expires with the run. No other credential
is needed.

## Repository settings

These cannot be set from a workflow file. Apply them once in the repository
settings and keep them:

- **Ruleset for `main`**: block force pushes and deletions, require a pull
  request before merging.
- **Ruleset for `develop`**: block force pushes and deletions.
- **Ruleset for tags `v*`**: block tag updates and deletions. This is the
  server-side half of the immutability rule; the preflight is the other half.
- **Required status checks** on `main`: `Fast checks`, `Tests (race)`,
  `Security scans (Linux)`, `Security scans (Windows)` and `Quality gate`.
  These are the job names from `ci.yml`; a required check that never runs blocks
  the merge forever.
- **Secret scanning and push protection**, if the plan offers it. `gitleaks`
  covers the history in CI either way.
- **Dependabot alerts and security updates** for the Go modules, the workflows
  and the Gradle project.
- **Private vulnerability reporting**, which `SECURITY.md` points reporters at.
- **GitHub Code Security**, only if the SARIF upload should feed the Security
  tab. The pipeline does not depend on it: the reports are always artifacts and
  the quality gate always parses them. Set the repository variable
  `ENABLE_CODE_SCANNING=true` to turn the upload on.

## Permissions

| Job | `contents` | `security-events` |
|---|---|---|
| `checks`, `test`, `security-windows`, `quality`, `build` | read | none |
| `security` | read | write, used only when `ENABLE_CODE_SCANNING` is true |
| `preflight` | read | none |
| `release` | write | none |
| called CI workflow from `release` | read | write for the optional upload |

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
validates workflows in CI. The same parse is available directly:

```bash
python scripts/ci/check-yaml.py .github/workflows/*.yml .github/dependabot.yml
```

`scripts/ci/preflight.sh` is the release gate on a workstation. It checks:

- the local Go version against the `go` directive in `go.mod`, using the
  effective toolchain (the default `GOTOOLCHAIN=auto` switches to the version
  from `go.mod`, exactly like `scripts/ci/build.sh` does);
- a clean tree for tracked files, `HEAD` equal to `origin/main`, and no commits
  on `origin/develop` that are missing from `main`;
- gofmt, `go vet`, `go mod tidy -diff` (which never rewrites the files),
  actionlint, staticcheck, gosec with the CI filter, govulncheck and gitleaks;
- two builds of the same commit into ignored directories with identical
  `SHA256SUMS` and a passing `sha256sum -c`;
- a successful push run of `ci.yml` for the exact commit.

It needs `git`, `gh` (authenticated), `go`, `actionlint`, `staticcheck`,
`gosec`, `govulncheck` and `gitleaks`; a missing tool fails with the install
command:

```bash
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
go install github.com/zricethezav/gitleaks/v8@v8.30.1
```

`scripts/ci/tag-release.sh v1.0.7` checks that the tag does not exist locally
or on `origin`, runs the preflight, creates the annotated tag on `HEAD` and
pushes that single ref once, without `--force`.

`scripts/ci/release-guard.sh <tag> <commit>` compares the `commit.txt` of an
existing release with the commit being released. It is used by the preflight job
and again right before publishing.

Build the release binaries and verify reproducibility by hand:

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
| `security-results-windows` | gosec SARIF from the Windows build | 14 days |
| `binaries` | Linux and Windows amd64/arm64 binaries, `SHA256SUMS` | 14 days |
| `android-apk` | `maillens-debug.apk` or `maillens-release.apk` | 14 days |

The release job downloads `binaries` and `android-apk` from the same run, writes
the flat `SHA256SUMS` and `commit.txt`, and attaches every file as a release
asset.

## Android

The workflow checks for `mobile/android/app/build.gradle.kts`:

- when the file is absent, the job stays green, writes a note to the step
  summary and uploads no APK;
- on branch pushes and pull requests it installs JDK 17, the Android SDK,
  build-tools 35.0.0, NDK 27.2.12479018 and gomobile, builds the arm64 AAR and
  runs `./gradlew assembleDebug`;
- when called from `release.yml` with `release: true`, it decodes the release
  keystore from secrets and runs `./gradlew assembleRelease`.

A pull request runs the debug build only, and the four signing values are
expressions that evaluate to an empty string unless `release` is true.

After a release build the workflow verifies the APK before uploading it:

- `apksigner verify --print-certs` must report exactly one signer, and its
  certificate SHA-256 digest must be
  `069b46322676f59ea05bee61488d0d15b85bc35711c5f5ebc2d741e2cb88132f`. Another
  key would be rejected by Android on update.
- `aapt2 dump badging` must report the `versionName` and `versionCode` that were
  passed in, so the tag and the manifest cannot drift apart.

Keep the keystore and its password backed up. Losing them makes future updates
impossible for an already installed app. The first transition from a
debug-signed APK to the release key requires one uninstall; after that, updates
install over the previous release because the key and `applicationId` match and
`versionCode` increases.

## Known limitations

- **actionlint is installed at run time.** It is pinned by version, not by SHA,
  because it is a Go tool rather than an action. The Go checksum database
  verifies its module.
- **gitleaks scans the reachable git history**, not only the working tree. A
  secret committed earlier and removed later still fails the gate. The
  allowlist in `.gitleaks.toml` matches the exact fake credentials used by
  tests and documentation; no path is exempt, so a real key in a test file is
  still reported.
- **The Windows binaries are cross-compiled and not executed in CI.** The
  Windows job compiles and scans the Win32 code, but only the Linux binary is
  run, so window focus and toasts are not exercised automatically.
- **Coverage is measured on Linux.** The gate requires 80 percent of library
  statements. The `cmd/maillens` package is excluded: it is flag parsing,
  wiring and Win32 glue, covered by the build, the smoke test and manual runs
  rather than unit tests. Local Windows coverage of the remaining packages is
  close to CI because the Windows-only files are small.
- **`go test -race` needs cgo.** The Linux runner has a C toolchain, so race
  detection runs there. On a local Windows machine with `CGO_ENABLED=0` the
  race run is not available; use the Linux scripts or a container.
- **The release has no manual dispatch.** A manual run would check out the
  branch tip instead of the tag, so assets could silently differ from the tag.
  Re-run the failed tag workflow from the Actions tab instead: the tag ref and
  the event payload are preserved.
- **A published release is never overwritten.** Re-running the workflow after a
  successful publication fails on purpose. Publish the next patch version.
- **No Docker images and no external deployment.** Deployment means a GitHub
  Release with binaries, the APK and checksums. There are no servers to update.
