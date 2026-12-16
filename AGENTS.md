# AGENTS.md

Rules for agents (and people) changing tpfn. What tpfn is and how to use it: [README.md](README.md).

tpfn is developed in a private repository, `tapfuncojp/tapfun-cli-dev` (branches, pull requests, internal issues, Dependabot). The public repository, `tapfuncojp/tapfun-cli`, only receives the published versions: one commit per version, made by the publish workflow (see Releases). It has no issues; publishers send bug reports and requests by email (see Reports from publishers). Everything in this repository becomes public at the next version, so do not write internal hostnames (the test environment's host is confidential), account IDs, internal issue links or anything else that is not meant for publishers.

## Commits

Commits are made as the company, never as a person: author and committer `TapFun <oss@tapfun.co.jp>`. In a clone, run

```bash
git config user.name TapFun
git config user.email oss@tapfun.co.jp
git config core.hooksPath .githooks   # the pre-commit hook refuses any other identity
```

CI (`commit-identity`) fails on pushes and pull requests from this repository whose commits are made as anyone else (Dependabot and merges made on GitHub are allowed).

## Layout

| Path | What |
| --- | --- |
| `cmd/tpfn` | `main` |
| `internal/cli` | Commands (cobra). One file per group |
| `internal/api` | HTTP client, error mapping |
| `internal/output` | The output contract: JSON on stdout, `{"error":{...}}` on stderr, exit codes |
| `internal/config`, `internal/secret` | Profiles and directory bindings; credentials (OS keychain or a 0600 file) |
| `internal/zipcheck` | Build zip checks (the same rules as the Publisher Console and the TapFun uploader) |
| `internal/agent` | Detects the agent harness for the `User-Agent` |

The server side (the Publisher API `/api/publisher/v1` and the Web API `/api/v1`) is in TapFun's main repository. The public spec is https://tapfun.dev.

## The contract (do not break it)

- stdout carries only the result: JSON, or Markdown for `tpfn docs get`. Progress, notices and prompts go to stderr.
- Every error goes through `output.Error` with a stable `code`, a `message`, and a `hint` that says what to do next.
- Exit codes in `internal/output` are fixed. Add new ones at the end.
- Flag and command names stay stable: `get` not `info`, `--force` not `--yes`, `list` for lists.
- A destructive command calls `Env.Confirm` (a prompt in a terminal, `--force` otherwise).
- Every API call honors `--dry-run` (it goes through `Env.Publisher` / `Env.WebAPI`, which print the request and stop).
- No secrets in output unless the user asked for them (`apps credentials --show`). `--dry-run` redacts the Authorization header.

## Adding a command

1. Give it a `Short` that says what it does in the user's words, and a `Long` with what a person or an agent needs to use it correctly.
2. Wrap it with `with(cmd, &Schema{...}, "<keywords>")`. The schema is what `tpfn schema` prints; the keywords are extra words `tpfn cli search` matches (think of how someone would describe the task).
3. Add a case to `TestSearchFindsTheRightCommand` if it is a common task.
4. Update the command table in README.md and README.ja.md.

## Checks

```bash
go vet ./...
go test ./...
gofmt -l .
```

## Reports from publishers

Publishers email bug reports and requests to oss@tapfun.co.jp (README, "Feedback"). The public repository has Issues turned off, and `pull-requests.yml` closes its pull requests with that address.

- Fix it here, with a branch and pull request in this repository. Reporters cannot see this repository: do not send them links to its issues, pull requests or commits; say in words what changes and which version has the fix.
- If a report contains a token or app credential, ask the reporter to revoke the token (Publisher Console, "CLI (tpfn) & tokens") or rotate the key (`tpfn apps rotate-key`).

## Releases

Versions are made in the development repository and published to the public one as one commit each:

1. In `CHANGELOG.md`, rename `## Unreleased` to the version (`## v1.2.3`) and write what changed for publishers. That section becomes the commit message and the release notes.
2. Run the **publish** workflow of `tapfuncojp/tapfun-cli-dev` with the version, first with **dry-run** (the default) to see the commit, then without. It:
   - tests, then makes one commit by `TapFun <oss@tapfun.co.jp>` on the public `main` with this repository's files at that point, leaving out the paths marked `export-ignore` in `.gitattributes` (development-only files)
   - tags it `v1.2.3` in the public repository (and tags the source commit here)
3. The tag starts the **release** workflow of the public repository (it runs only there), which:
   - builds with GoReleaser; the release is created as a draft, filled, then published, and is immutable afterwards
   - signs and notarizes the macOS binaries with the macOS secrets (below). If they are missing, it still releases them, unsigned, with a warning, and README.md (Verify a download) no longer matches the release
   - signs `checksums.txt` with cosign, keyless (`checksums.txt.sigstore.json`)
   - attaches build provenance (`actions/attest-build-provenance`)

   If the tag does not start the release workflow (GitHub did not deliver the push event; it happened with v0.1.0, the push that brought the workflows), run **push tag again** with the version. It pushes the same tag again with the deploy key, and refuses a version that already has a release.

The public repository accepts pushes to `main` and `v*` tags only from the publish deploy key (`PUBLIC_REPO_DEPLOY_KEY` here); its other workflow (`pull-requests.yml`) closes pull requests with a pointer to the email address. Release only after it is public (the release workflow stops otherwise: keyless signatures and provenance name the repository in public logs).

The macOS binaries are signed as `Developer ID Application: TapFun K.K. (4CDC6AR642)`. The certificate expires on 2028-01-15: renew it before then and replace `MACOS_SIGN_P12` and `MACOS_SIGN_PASSWORD`. README.md (Verify a download) names this identity and team ID in its `codesign` check; change it if they change.

The Windows binary is not Authenticode-signed yet. README.md (Verify a download) says so; change it in the version that starts signing it.

Secrets for macOS, in the public repository's `release` environment:

| Secret | What |
| --- | --- |
| `MACOS_SIGN_P12` | Developer ID Application certificate with its private key, `.p12`, base64 |
| `MACOS_SIGN_PASSWORD` | Password of the `.p12` |
| `MACOS_NOTARY_KEY` | App Store Connect API key (`.p8`), base64 |
| `MACOS_NOTARY_KEY_ID` | Its key ID |
| `MACOS_NOTARY_ISSUER_ID` | Its issuer ID |

Actions are pinned to commit SHAs; Dependabot updates them (in the development repository).
