# `mdpress doctor`

[English](doctor.md)

## 作用

输出当前运行环境信息，并检查目标项目是否具备最基本的 PDF / 项目可加载条件，适合在安装完成后或构建失败时快速排查问题。

## 语法

```bash
mdpress doctor [directory] [flags]
```

## 位置参数

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `[directory]` | 否 | 要检查的项目目录，省略时默认当前目录。 |

## 命令参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-r, --report <path>` | 空 | 将检查结果写入 `.json` 或 `.md` 报告文件。 |
| `--config <路径>` | `book.yaml` | 检查指定的配置文件。相对路径先在当前工作目录查找，再到项目目录查找。 |
| `--strict` | 关闭 | 当任何错误级检查失败时以非零状态退出，可用作 CI 门禁。 |
| `-v, --verbose` | 关闭 | 输出详细日志。 |
| `-q, --quiet` | 关闭 | 省略日志，仍显示诊断结果。 |

## 检查内容

当前实现分两类输出：

环境信息：

- Go 运行平台信息
- Go 版本（建议 >= 1.26）
- 缓存目录状态

可用性检查：

- Chrome / Chromium 是否可用（用于 PDF 输出）
- Typst CLI 是否可用（只有当 Typst 也不可用时，缺少 Chrome 才会被报告为错误）
- Go 版本检查（>= 1.26）
- Git 是否可用（用于远程源构建）
- github.com 网络连通性
- 输出目录磁盘空间
- CJK 字体可用性（用于亚洲文本 PDF 渲染）
- PlantUML 可用性（当项目中检测到 PlantUML 图表时）
- 插件健康状态和可用性
- `book.yaml`、`SUMMARY.md` 和 `LANGS.md` 的存在性
- 项目是否可以成功加载
- Markdown 章节链接是否落在当前构建图谱内

## 示例

```bash
mdpress doctor
mdpress doctor ./my-book --config release.yaml
mdpress doctor --strict
mdpress doctor --report doctor-report.json
```

## 注意事项

- 默认情况下，诊断结果中出现错误不会改变退出状态。在 CI 中加上 `--strict`，错误级检查失败时命令就会返回非零状态。无论是否开启严格模式，项目目录无法访问或报告写入失败都会导致命令失败。
- `--verbose` 提供详细输出，包括精确的磁盘空间、Go 版本解析详情和每项检查的详细错误信息。
- PlantUML 可用性仅在项目中检测到 PlantUML 图表时才进行检查。
- 插件检查验证路径存在性和可执行性。
- 找不到 Chrome 或 Chromium 时，无法使用 `--format pdf`。如果已安装 Typst，`doctor` 会提示可用 `--format typst` 生成 PDF。
- 如果目录没有 `book.yaml` 但存在 `SUMMARY.md`，当前实现会尝试按自动发现方式加载项目。
- 诊断过程保留书稿原样。使用 `--report` 时，mdPress 会将报告写入指定路径。
