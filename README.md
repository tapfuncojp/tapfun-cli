# tpfn — the TapFun command-line tool for publishers

[日本語](README.ja.md)

`tpfn` is a single binary for publishers who ship games on [TapFun](https://tapfun.co.jp), for both cloud gaming and Web Apps. It is designed to be used by people, by CI, and by AI coding agents.

- Upload, check, release and roll back game builds
- Read and change app settings (maintenance mode, callback URL, launch URL, exe launch parameters, ...)
- Get an app's credentials, call the Web API, compute and verify signatures
- Read the numbers and records the Publisher Console shows: stats, sales, purchases, callback history, subscription notifications, leaderboards, players
- Change store listing images and manuals
- Send signed test callbacks to your game server, exactly as TapFun does
- Read the integration spec from the [developer portal](https://tapfun.dev)

## Install

With Go 1.26 or later:

```bash
go install github.com/tapfuncojp/tapfun-cli/cmd/tpfn@latest
```

Or download a binary for your OS from [Releases](https://github.com/tapfuncojp/tapfun-cli/releases) and put `tpfn` (`tpfn.exe` on Windows) on your `PATH`.

### Verify a download

Releases are built by GitHub Actions from version tags and cannot be changed after they are published ([immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)). With the [GitHub CLI](https://cli.github.com/):

```bash
gh release verify-asset <tag> tpfn_<version>_<os>_<arch>.tar.gz -R tapfuncojp/tapfun-cli
gh attestation verify tpfn_<version>_<os>_<arch>.tar.gz -R tapfuncojp/tapfun-cli
```

On Windows the archive is a `.zip` (`tpfn_<version>_windows_<arch>.zip`); the same `gh` commands work on it.

`checksums.txt` is also signed by the release workflow with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) (keyless, Sigstore):

```bash
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github\.com/tapfuncojp/tapfun-cli/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --ignore-missing -c checksums.txt
```

On Windows (PowerShell), compare the hash with the line for the zip in `checksums.txt`:

```powershell
(Get-FileHash tpfn_<version>_windows_<arch>.zip -Algorithm SHA256).Hash.ToLower()
Select-String tpfn_<version>_windows_<arch>.zip checksums.txt
```

The macOS binaries are signed with TapFun's Developer ID and notarized by Apple. Check the signature with `codesign`:

```bash
codesign --verify --strict --verbose=2 tpfn
codesign -dv --verbose=4 tpfn 2>&1 | grep -E '^(Authority|TeamIdentifier)='
```

The first command prints `valid on disk` and `satisfies its Designated Requirement`. The output of the second includes `Authority=Developer ID Application: TapFun K.K. (4CDC6AR642)` and `TeamIdentifier=4CDC6AR642`.

These commands check the signature, not the notarization. Gatekeeper checks the notarization when you first run a downloaded `tpfn`. A notarization ticket cannot be stapled to a standalone binary like `tpfn`, so Gatekeeper looks for the ticket online: run it for the first time while connected to the internet. The macOS binaries of v0.1.0 are not signed.

The Windows binary is not Authenticode-signed yet. If Windows blocks a downloaded `tpfn.exe`, run `Unblock-File tpfn.exe` in PowerShell.

## Quick start

```bash
tpfn auth login --host https://<TapFun host>   # log in with your Publisher Console account
tpfn apps list                  # your apps
tpfn builds check MyGame.zip --app mygame
tpfn builds upload MyGame.zip --app mygame
tpfn builds release <versionId> --app mygame
```

Not sure which command you need? Ask tpfn:

```bash
tpfn cli search "turn on maintenance mode"
```

## Authentication

tpfn uses two kinds of credentials.

| What | For | How to get it |
| --- | --- | --- |
| **Publisher login** | Managing your apps: builds, settings, credentials, save data, sales and records, images (the Publisher API) | `tpfn auth login` (on your computer), or a **publisher token** from the Publisher Console's "CLI (tpfn) & tokens" page (for CI) |
| **App credentials** (Bearer token `<AppID>_<apiKey>` and sigKey) | The Web API and signatures, the same values your game server uses | `tpfn apps credentials <app> --save`, or the environment variables below |

`tpfn auth login` uses OAuth device authorization: tpfn shows a URL and a code, you open the URL, log in to the Publisher Console, check that the code matches and approve. The login lasts 90 days from its last use; see and revoke it on the Publisher Console's "CLI (tpfn) & tokens" page.

tpfn picks the publisher credentials in this order:

1. `TAPFUN_PUBLISHER_TOKEN` (a publisher token from the Publisher Console)
2. the login saved in the profile: `--profile`, then `TPFN_PROFILE`, then a profile bound to the current directory (`tpfn auth activate`), then `default`

and the app credentials from `TAPFUN_BEARER_TOKEN` / `TAPFUN_SIG_KEY`, then from the profile.

Credentials are kept in the OS keychain (macOS Keychain, Windows Credential Manager, Secret Service on Linux). Where there is none, they go to `credentials.json` (readable only by you) next to the config. `tpfn auth status` shows what is used and where it came from.

### Rotating an app's keys

The apiKey (the Bearer token) and the sigKey can be replaced without downtime. The current key is kept as the previous key and keeps working until you delete it:

```bash
tpfn apps rotate-key sigKey --app mygame --save     # a new sigKey, saved in the profile
# switch your game server to the new key
tpfn apps delete-previous-key sigKey --app mygame   # the previous key stops working
```

While the previous sigKey is kept, callbacks carry `X-TapFun-Signature` (previous key) and `X-TapFun-Signature-Next` (new key); accept either. `tpfn callback verify --signature-next` checks both. Rotating needs a Write role on the publisher and the email code, as `tpfn apps credentials` does.

### Environments and profiles

tpfn has no default host. Give the TapFun host once, when you log in (production is `https://tapfun.co.jp`; for the test environment use the host your TapFun contact gave you). It is kept in the profile, and later commands use it. Use a profile per environment:

```bash
tpfn auth login --host https://tapfun.co.jp                  # the "default" profile
tpfn auth login --profile test --host https://<TEST_HOST>
tpfn auth activate test ~/src/mygame      # commands run in this directory use the test profile
tpfn auth list
```

A profile's saved login and app credentials are sent only to the host they were saved for. If `--host` or `TAPFUN_HOST` names another host, tpfn stops with `host_mismatch` instead of sending them there.

### CI

Issue a publisher token in the Publisher Console ("CLI (tpfn) & tokens"), store it as a secret, and:

```yaml
- run: go install github.com/tapfuncojp/tapfun-cli/cmd/tpfn@v<X.Y.Z>   # pin the version you have tried
- run: tpfn builds upload build/MyGame.zip --app mygame --release --force
  env:
    TAPFUN_HOST: https://tapfun.co.jp
    TAPFUN_PUBLISHER_TOKEN: ${{ secrets.TAPFUN_PUBLISHER_TOKEN }}
```

## Commands

| Command | What it does |
| --- | --- |
| `tpfn auth login / logout / status / list / delete / activate / deactivate` | Log in, see the credentials in use, manage profiles |
| `tpfn apps list / get / update / credentials / rotate-key / delete-previous-key / car-info` | Your apps, their settings and credentials, rotating keys; where a cloud gaming app's save data is kept |
| `tpfn builds check / upload / list / wait / release / delete / deploy` | Game builds (cloud gaming, Ubitus) |
| `tpfn savedata get` | Download a player's save data (cloud gaming) |
| `tpfn events list` | Client API requests your game sent |
| `tpfn stats get` | Totals for a period: the numbers of the Publisher Console's Overview |
| `tpfn sales monthly / summary` | Monthly sales and the sales summary |
| `tpfn purchases list / get` | Search all purchases of an app, show one |
| `tpfn subscriptions list` | Subscription contracts (Web Apps) |
| `tpfn subscription-events list / get / resend` | Subscription notifications, resending their callbacks (Web Apps) |
| `tpfn players list`, `tpfn energy list` | Players who played, energy used (apps sold by play time) |
| `tpfn times list` | Play time records per player (apps sold by play time) |
| `tpfn leaderboards list / entries list / entries delete` | Leaderboards and their entries |
| `tpfn via-publisher-users list` | Players linked to your own user IDs |
| `tpfn media get / set / add / set-list / remove` | Store listing images and manuals; loading images of Ubitus apps |
| `tpfn webapi ...` | The Web API: `create-session`, `purchases`, `subscription`, `subscription-events`, `photos`, `leaderboard`, `custom-event`, `via-publisher-user` |
| `tpfn sign purchase` | The `sig` of purchaseItem |
| `tpfn callback list / get / verify / send / resend` | The callbacks TapFun sent and your server's responses; check an `X-TapFun-Signature`, send a signed test callback to your server, resend a failed callback |
| `tpfn docs list / search / get` | The integration spec on tapfun.dev, as Markdown |
| `tpfn cli search`, `tpfn schema` | Find commands, see the HTTP request a command makes |
| `tpfn agent setup` | Write instructions for AI coding agents into the project's `AGENTS.md` |

Run `tpfn <command> --help` for details.

## Output

- Results are JSON on stdout (`tpfn docs get` prints Markdown). Nothing else is written to stdout.
- Progress and notices go to stderr (`--quiet` or `TPFN_QUIET=1` silences them).
- Errors are one JSON object on stderr: `{"error":{"code":"...","message":"...","hint":"..."}}`.
- `--dry-run` prints the HTTP request instead of sending it, without needing credentials.
- Destructive commands ask for confirmation in a terminal. Without one they need `--force`.

| Exit code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Unexpected error |
| 2 | Wrong flags or arguments |
| 3 | Not logged in, or the credentials were rejected |
| 4 | Not found |
| 5 | A confirmation was needed and not given |
| 6 | TapFun answered with an error |
| 7 | TapFun could not be reached |
| 8 | A check found problems (`builds check`, `callback verify`, `callback send`); the report is on stdout |

## For AI agents

tpfn is built to be driven by coding agents:

- **Find commands by intent**: `tpfn cli search "<what you want to do>"` returns up to five commands as JSON. Do not walk `--help` trees.
- **See the request**: `tpfn schema <command>` or `--dry-run`.
- **Logging in**: a blocking login would hide the URL from the user, so run `tpfn auth login --start`, show the user the `verificationUri` and `userCode`, and after they approve run `tpfn auth login --finish`.
- **Email codes**: `tpfn apps credentials` sends a code by email the first time. Without a terminal it stops with `verification_code_sent`; ask the user for the code and run it again with `--code`.
- **Progress**: with `--progress json` (or `TPFN_PROGRESS=json`), notices, warnings and progress on stderr are one JSON object per line, e.g. `{"event":"progress","phase":"create","status":"Creating","elapsedSeconds":240,"still":true}`. Long waits (uploads, version creation, Ubitus transfers and deploys) report at least once a minute.
- **Less to read**: `--fields id,amount,createdAt` prints only those fields (of each row of a list, or of the one object a `get` returns). If none of them is there, a warning lists the fields there are.
- **Errors** always have a `code` and usually a `hint` that says what to do next.
- **Lists**: most lists are newest first; when the result's `next` is not null, pass it to `--before` for older rows. Period totals (`stats`, `players`, `energy`, `subscriptions`) use `--page` and `pagination.hasNext` instead. `--all` reads every page and prints one list (up to 10,000 rows; `"truncated": true` when it stops there).
- **The spec**: `tpfn docs search "<topic>"`, then `tpfn docs get <page>#<section>`.

To teach the agents of a project, run `tpfn agent setup` in it. It writes a short section on using tpfn into `AGENTS.md` (`--file CLAUDE.md` for another file), and running it again replaces only that section.

tpfn tells TapFun which agent is running it (Claude Code, Codex, Cursor, Gemini CLI, ... or `AI_AGENT`) in its `User-Agent`. It sends no telemetry.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `TAPFUN_PUBLISHER_TOKEN` | Publisher token (CI). Used before any saved login |
| `TAPFUN_HOST` | TapFun host (there is no default; usually kept in the profile by `tpfn auth login --host`) |
| `TAPFUN_APP` | Default app (ID or path) |
| `TAPFUN_BEARER_TOKEN`, `TAPFUN_SIG_KEY` | App credentials for the Web API and signatures |
| `TPFN_PROFILE` | Profile to use |
| `TPFN_CONFIG_DIR` | Where the config is kept (default: the OS config directory + `/tpfn`) |
| `TPFN_KEYRING` | `false` to keep credentials in a file instead of the OS keychain |
| `TPFN_QUIET` | `1` to silence notices |
| `TPFN_PROGRESS` | `json` to write notices and progress on stderr as JSON lines (`--progress json`) |
| `TAPFUN_DOCS_URL` | Developer portal (default `https://tapfun.dev`) |

## Feedback

Email bug reports and requests to oss@tapfun.co.jp, in English or Japanese. The output of `tpfn version`, the command you ran and what it printed (with the error on stderr) help. Do not send tokens or app credentials (apiKey, sigKey). Report vulnerabilities as [SECURITY.md](SECURITY.md) says.

This repository receives one commit per published version, so it takes no issues or pull requests. What changed in each version is in [CHANGELOG.md](CHANGELOG.md) and on the [Releases](https://github.com/tapfuncojp/tapfun-cli/releases) page.

## License

[MIT No Attribution](LICENSE). The licenses of the software tpfn includes (Go and the Go modules it uses) are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES), which is also in every release archive.
