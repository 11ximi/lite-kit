# lite-kit

Shared pure-Go foundation modules for `lite-*` desktop applications (`lite-music`, `lite-wsl`, etc.).

`lite-kit` intentionally stays small, pure Go (`CGO_ENABLED=0`), and **free of `github.com/egoist/mygo` dependencies** so consumer apps can upgrade MyGo independently and test all foundation logic headlessly on any platform.

For the full 3-layer family governance charter (`lite-kit` vs. `lite-ui` vs. `lite-*` apps), see [ARCHITECTURE.md](ARCHITECTURE.md) and [AGENTS.md](AGENTS.md).

## Packages

| Package | Purpose |
| --- | --- |
| `atomicfile` | Crash-safe atomic file & JSON writes (temp + fsync + Windows-safe rename), size-limited reads, and corrupt-file backup |
| `platform` | Process memory working-set trimming (`TrimProcessMemory`, `IdleTrimmer`, `ConfigureTrayMemory`), Windows build/material detection, current-user Run autostart helpers, and `--minimized` flag detection |
| `theme` | Canonical Arc Light/Dark base palettes, contrast math, accent normalization/presets, and UI/mono font stack validation |
| `i18n` | English-source-key translation catalog (`T`, `TC`, `Tf`, `N`, `Resolve`, relative dates) plus `i18n/i18ncheck` AST test verifier |
| `setup` | Pure-Go Windows installer/uninstaller engine (Win32 process check, atomic copy, `Uninstall.exe` copy, COM shortcuts, registry, content-hashed Windows Shell icon cache refresh, same-volume fast uninstall + worker fallback) |
| `updater` | Generation-isolated auto-update state machine with periodic checks, throttled progress, rollback tracking, and busy-deferral hooks |
| `packaging` | Pure-Go release metadata/changelog validation, thin NSIS self-extractor generation, portable ZIP packaging, and SHA256SUMS |
| `cmd/litekit-ci` | CLI wrapping `packaging` for local checks and GitHub Actions |

## Verification

```sh
CGO_ENABLED=0 go test -race -count=1 ./...
go vet ./...
```
