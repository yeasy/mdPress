# 贡献指南

[English](CONTRIBUTING.md)

感谢你对 mdPress 的关注！我们欢迎各种形式的贡献。

## 如何贡献

### 报告 Bug

如果你发现了 Bug，请在 [GitHub Issues](https://github.com/yeasy/mdpress/issues) 中提交，包含以下信息：

- 操作系统和版本
- Go 版本（`go version`）
- Chrome/Chromium 版本
- mdPress 版本（`mdpress --version`）
- 复现步骤（最好附带最小可复现的 `book.yaml` 和 Markdown 文件）
- 期望行为与实际行为
- 相关日志（使用 `--verbose` 获取详细日志）

### 功能建议

欢迎提交功能建议，请在 Issue 中描述：

- 你想解决的问题
- 建议的解决方案
- 可能的替代方案
- 该功能适合放在哪个版本（参见 [路线图](docs/ROADMAP_zh.md)）

### 提交代码

1. Fork 本仓库
2. 创建功能分支：`git checkout -b feature/my-feature`
3. 安装 pre-commit hook：`make hooks`
4. 编写代码并添加测试
5. 提交更改：`git commit -m "feat: 添加新功能"`
   pre-commit hook 会运行 gofmt 检查、go vet、golangci-lint（如已安装）、编译检查和快速测试。
   安装指定版本的 linter：
   `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2`
6. 推送分支：`git push origin feature/my-feature`
7. 创建 Pull Request，描述你的变更内容和动机

## 开发环境搭建

### 前置要求

- Go 1.26.7 或更高版本：即 `go.mod` 中的 `go` 行，CI 和安装指南也以此为准。在默认的 `GOTOOLCHAIN=auto` 下，go 命令会用 `go.mod` 中固定的 `toolchain` 版本构建本仓库，必要时自动下载
- Chrome 或 Chromium 浏览器（用于 PDF 生成相关的测试）
- GNU Make
- （可选）[golangci-lint](https://golangci-lint.run/) 用于代码检查

### 搭建步骤

```bash
# 1. 克隆仓库
git clone https://github.com/yeasy/mdpress.git
cd mdpress

# 2. 编译
make build

# 3. 运行测试
make test

# 4. 运行示例，验证构建结果
make example
```

### 常用开发命令

```bash
make build      # 编译二进制到 bin/mdpress
make test       # 运行所有测试（含竞态检测）
make check      # 格式化 + 静态检查 + 编译 + 快速测试（提交前检查）
make test-full  # 并行运行所有 Go 测试，含浏览器测试
make check-macos # Mac 应用的流程检查（需要装有 Xcode 的 Mac）
make assets     # 改动网页脚本后重新压缩（需要 Node，见 scripts/minify-web-assets.mjs）
make lint       # 代码静态检查（go vet + golangci-lint）
make fmt        # 格式化代码（gofmt）
make coverage   # 生成测试覆盖率报告（coverage.html）
make clean      # 清理构建产物
make example    # 使用 examples/ 构建示例 PDF
```

`make check`、`make test-full` 和 `make check-macos` 只跑改动可能影响的部分：相关代码和文件没变，就沿用上次的结果。改某一处时，先单独跑它的测试，例如 `go test ./internal/output -run TestSitePages` 或 `scripts/check-macos.sh ReaderTurn`，提交前再完整跑一次。需要全部重跑时（例如 Chrome 升级后），用 `scripts/test-full.sh -count=1` 和 `scripts/check-macos.sh --force`。

## 代码规范

### 代码风格

- 遵循 Go 标准代码风格，使用 `gofmt` 格式化
- 行宽不超过 120 字符（建议）
- 所有导出的函数、类型和方法必须有文档注释
- 注释统一使用英文，保持一致性

### 项目结构约定

| 目录 | 说明 | 注意事项 |
|------|------|----------|
| `cmd/` | CLI 命令定义（cobra） | 命令文件以功能命名，不含业务逻辑 |
| `internal/` | 内部包，不对外暴露 | 每个子包职责单一，通过接口解耦 |
| `pkg/utils/` | 通用工具函数 | 仅放置无业务依赖的纯工具函数 |
| `tests/` | 集成测试和端到端测试 | 单元测试放在对应包的 `_test.go` 中 |
| `themes/` | 主题 YAML 配置文件 | 新增主题需同时更新 `internal/theme/builtin.go` |
| `examples/` | 示例项目文件 | 用于文档展示和 `make example` |

### 错误处理

- 使用 `fmt.Errorf("xxx: %w", err)` 包装错误，保留调用链
- 尽量返回有意义的错误信息，帮助用户定位问题
- 避免使用 `panic`，除非是程序初始化阶段不可恢复的错误

### 日志

- 使用标准库 `log/slog` 进行日志输出
- `--verbose` 模式下输出 Debug 级别日志
- 正常模式下只输出 Info 及以上级别

## 提交信息规范

遵循 [Conventional Commits](https://www.conventionalcommits.org/) 规范：

```
<type>(<scope>): <description>

[optional body]

[optional footer]
```

常用 type：

| type | 说明 |
|------|------|
| `feat` | 新功能 |
| `fix` | Bug 修复 |
| `docs` | 文档变更 |
| `style` | 代码格式（不影响逻辑） |
| `refactor` | 重构 |
| `test` | 测试相关 |
| `chore` | 构建/工具链变更 |
| `perf` | 性能优化 |

示例：

```
feat(config): 添加 SUMMARY.md 自动发现支持

当 book.yaml 中未定义 chapters 时，自动在同目录下查找
SUMMARY.md 并解析章节结构。

Closes #42
```

## 测试要求

### 单元测试

- 新增功能必须有对应的单元测试
- 测试文件放在对应包目录下，以 `_test.go` 结尾
- 使用 Go 标准测试框架（`testing` 包）
- 测试函数命名：`TestXxx_描述`（如 `TestParseConfig_EmptyChapters`）

### 测试覆盖率

- 核心包（config、markdown、renderer、toc、crossref）目标覆盖率 ≥ 80%
- 新增代码的测试覆盖率不应低于现有水平
- 运行 `make coverage` 查看覆盖率报告
- Ubuntu 测试会在 GitHub Actions 任务摘要中显示覆盖率，并保留 `coverage.txt` 七天。提交 PR 或推送到主分支时，Go 语句覆盖率相比基准提交最多可下降 1 个百分点。变更行按 Go 插桩范围统计，覆盖率目标为 70%，允许低 5 个百分点。没有缓存时会重跑基准版本的测试。

### 集成测试

- 涉及多个模块协作的功能，需要在 `tests/` 目录下添加集成测试
- 集成测试应使用 `tests/testdata/` 下的测试数据

### 端到端测试

- 涉及 CLI 命令和文件 I/O 的功能，需要添加端到端测试
- PDF 生成相关的测试可使用 build tag 标记（如 `//go:build e2e`），避免 CI 环境无 Chromium 时失败

### Golden 测试（快照测试）

Golden 测试是基于快照的回归测试，用于验证 HTML 生成输出是否符合预期。它们能够捕捉到对渲染输出的意外改变。

- **运行 Golden 测试**：`go test ./tests/golden/...`
- **更新 Golden 文件**：`go test ./tests/golden/... -update`
- **何时更新**：仅在对 HTML 输出进行了刻意变更（样式、结构、功能）后再更新 Golden 文件。Golden 文件存储在 `tests/golden/testdata/golden/` 中
- **工作原理**：测试将 Markdown 输入渲染为 HTML，对易变字段（如日期）进行规范化处理，然后与之前保存的 Golden 文件进行对比。首次运行时，Golden 文件会被创建，测试会跳过以便进行人工审查。

### 真实样本回归测试

- 涉及 GitBook 兼容、章节链接、目录解析、多语言等能力的改动，除了合成测试外，应至少用一个真实书籍样本做回归
- 建议优先使用 `docker_practice`（深层 SUMMARY.md、图片、章节互链）和 `learning_pickleball`（LANGS.md、双语目录行为）这两类样本
- 如果行为仍有边界或限制，请在 README 或 ROADMAP 中明确写出，不要只让测试或代码隐含表达

## PR 审查流程

1. 创建 PR 后，CI 会自动运行测试和 lint
2. 至少需要一位维护者的 Code Review 通过
3. 所有 CI 检查必须通过
4. PR 描述应包含：变更内容、动机、测试方法
5. 如有 Breaking Change，需在 PR 描述中明确说明

## 文档贡献

[中文手册](docs/manual/zh/SUMMARY.md)和[英文手册](docs/manual/en/SUMMARY.md)应同步更新。操作步骤写在读者实际会用到的章节，README 和常见问答可以直接链接过去。新增命令参数时，请同步更新命令参考，在新项目中运行示例，并写清读者应看到哪个文件或界面。架构有变化时，同步更新两种语言的架构说明。

在仓库根目录运行以下命令，可以检查本地链接和命令示例，并逐册检查章节文件与链接锚点。

```sh
go test ./cmd -run TestDocumented
go run . validate --strict docs/manual/en
go run . validate --strict docs/manual/zh
```

## 发布清单

有几个文件带有版本号或发布日期，若不一起更新就会互相脱节。打 tag 发布前，请在同一个提交里全部更新：

| 文件 | 需更新的内容 |
| --- | --- |
| `cmd/root.go` | `defaultVersion` |
| `CHANGELOG.md` | 把 `[Unreleased]` 下的条目移到新版本标题下并补上日期 |
| `docs/ROADMAP.md`、`docs/ROADMAP_zh.md` | 在版本总览中标记该版本已发布，把「即将发布/规划中」小节改为已发布，并刷新 `最后更新` 行 |
| `docs/ARCHITECTURE.md`、`docs/ARCHITECTURE_zh.md` | 头部的 `版本` 与 `更新日期` 行 |

`make bump VERSION=x.y.z` 会一步改好这些文件。README 里的下载示例自动使用最新正式发布的版本。

### 打 tag 与发布失败

- 在 `main` 上的提交打 tag 并推送（`git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`）。打 tag 前先在本地对该提交跑完检查：`make check`、完整的 `go test -race ./...`（包含 `make check` 跳过的浏览器测试），页面排版有改动时还要在 Linux 上跑浏览器测试。能否发布以本地结果为准。Release 工作流不跑测试；全部发布完之后，最后一个任务才报告该提交的 CI 结果。如果失败，先查原因：没分到机器的任务重跑即可，真实的问题在下一个补丁版本中修复。
- 发布构建可复现：二进制用 `-trimpath` 编译，文件时间和写入的构建时间都取自提交，同一个 tag 重新构建得到逐字节相同的压缩包。
- **tag 一经推送就不再移动或重推，已发布的产物也不会被替换。** 用户、包管理器和镜像可能已经下载并校验过该版本。发布在任何一步失败，都保留原 tag 不动，在 `main` 上修复后发布下一个补丁版本（`v1.4.2` 失败就发 `v1.4.3`），并在 `CHANGELOG.md` 里注明失败的版本。

## 许可证

向 mdPress 贡献代码，即表示你同意你的贡献将按 [MIT 许可证](LICENSE) 发布。
