# MyGo update interoperability regression

Run with `CGO_ENABLED=0 go test -count=1 -timeout 10m ./...` in this directory.
This separate module keeps MyGo out of the lite-kit runtime dependencies.

The test builds an isolated executable under `t.TempDir()` and calls MyGo
`v1.0.0-beta.15`'s actual `Updater.Check` and signed `Update.Install`, using
fresh test-only Ed25519 keys and local archives. It covers:

- Migrating a legacy installed manifest before updating and preserving the uninstaller.
- Reproducing an uninstaller removed by an old updater, then recovering it from the
  updated executable in a new process without rerunning setup.
- Rejecting an altered archive while preserving the installed application and user files.

Registration is supplied by a fake System. The probe never opens an application
window or changes actual installed applications, registry entries, or WSL distributions.
This checks file-swap behavior on Windows and Linux; macOS bundles and the native
tray/show/quit confirmation lifecycle require separate verification.
