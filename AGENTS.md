# AGENTS.md — lite-kit 开发规范

本文件约定 `github.com/11ximi/lite-kit` 的架构边界、编码纪律与发版验证清单。完整的家族三层分层规范见 [ARCHITECTURE.md](ARCHITECTURE.md)。

## 1. 仓库定位与红线

`lite-kit` 是 `lite-*` 桌面应用家族的 **Layer 0 纯 Go 底座**。

### 允许放进来的内容
- 跨 ≥2 个 `lite-*` 应用复用的纯 Go、无界面基础能力：`atomicfile`、`platform`、`theme`、`i18n`、`setup`、`updater`、`packaging`、`cmd/litekit-ci`。
- 与 OS 交互但可通过接口/注入在 Linux/macOS 上完整单元测试的底层封装（使用 `_windows.go` / `_other.go` 构建标签隔离）。

### 严禁放进来的内容
- **严禁在主模块 `go.mod` 引入 `github.com/egoist/mygo` 或任何 UI/GUI 依赖**（互操作回归测试一律放在独立模块 `integration/mygo/`）。
- **严禁依赖 cgo**（所有包必须通过 `CGO_ENABLED=0` 构建与测试）。
- **严禁塞入具体应用的业务领域逻辑**（WSL、音频、Docker、SSH 等）。

## 2. 提交与发版前必跑验证

```sh
gofmt -w .
test -z "$(gofmt -l .)"
go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
```

并验证 6 个桌面目标平台无 cgo 交叉编译通过：

```sh
for target in windows/amd64 windows/arm64 darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build ./...
done
```

若修改了 `setup` 清单、修复或卸载交接逻辑，同时验证 MyGo 互操作回归模块：

```sh
(cd integration/mygo && CGO_ENABLED=0 go test -count=1 -timeout 10m ./...)
```
