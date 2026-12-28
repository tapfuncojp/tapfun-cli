# Changelog

Each version is published to this repository as one commit; its section below is the commit message and the release notes.

## v0.1.2

- `tpfn builds check` and `tpfn builds upload` now stop when a file name in the zip is not UTF-8 (`non_utf8`; it was a warning): such names are garbled in the cloud and the game cannot find the files. The zip feature built into Japanese Windows and 7-Zip with its default settings write Shift_JIS names; with 7-Zip, use `7z a -mcu=on`. For Ubitus apps it is still a warning.
- `non_utf8` is no longer reported for names that are fine (a zip made on macOS, or a name with `~`).

## v0.1.1

- The macOS binaries are now signed with TapFun's Developer ID and notarized by Apple. How to check them: README, "Verify a download".

## v0.1.0

- First release of tpfn: log in (OAuth device flow or a publisher token), builds (check, upload, release, delete, Ubitus deploy), app settings and credentials (key rotation), sales and records (stats, purchases, callbacks, subscription notifications, players, leaderboards), store listing images, the Web API, signatures and test callbacks, and the integration spec from tapfun.dev.
- For AI coding agents: `tpfn cli search`, `tpfn schema`, `--dry-run`, JSON results and errors with hints, `--progress json`, `--fields`, `--all` and `tpfn agent setup`.
- The macOS and Windows binaries are not code-signed yet (README, "Verify a download").
