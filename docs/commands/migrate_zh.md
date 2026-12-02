# `mdpress migrate`

[English](migrate.md)

在原项目中转换 GitBook 或 HonKit 配置和受支持的 Markdown 模板标签。只想看看原书的发布效果，可以先用 `mdpress serve` 预览。[用 mdPress 发布已有的 GitBook 书稿](../MIGRATION_FROM_GITBOOK_zh.md)

## 用法

```sh
mdpress migrate [directory] [flags]
```

省略目录时使用当前工作目录。可以指定包含 `book.json`、Git Sync 配置文件 `.gitbook.yaml` 或独立目录文件 `SUMMARY.md` 的项目目录。

| 参数 | 作用 |
| --- | --- |
| `--dry-run` | 在终端列出预计的改动、说明和警告，供写入前核对。 |
| `--force` | 转换配置时，允许覆盖已有的 `book.yaml`。如需使用此参数，请先另存一份原配置。 |

## 示例

```sh
mdpress migrate ./my-gitbook --dry-run
```

先查看终端里的报告。提交了现有改动，或给项目留好副本后，再去掉 `--dry-run` 执行迁移。

```sh
mdpress migrate ./my-gitbook
mdpress validate ./my-gitbook
```

## 会改动哪些文件

- **配置文件。** 有 `book.json` 时，mdPress 会读取其中的书籍信息，在同一目录生成 `book.yaml`，默认使用 `technical` 主题并启用目录。自定义变量会使用 `book.*` 键名，让原文里的 `{{ book.product }}` 等引用继续生效。如果没有 `book.json`，就跳过配置转换。
- **章节目录。** 常规项目继续按 `SUMMARY.md` 的顺序编排。如果 `book.json` 指定了其他内容根目录或章节目录文件，生成的 YAML 会列出从那里读到的章节。Git Sync 项目则通过 `.gitbook.yaml` 定位正文目录和导航文件。
- **Markdown 文件。** `info` 提示块会转为 `> [!NOTE]`，代码标签会转为代码围栏，选项卡标题会转为四级标题。改写前，mdPress 会在原文件旁保存一份带 `.bak` 后缀的备份。即使跳过了已有的 YAML 配置，正文仍可能被改写。
- **迁移报告。** 命令在终端列出新建、修改和跳过的项目，以及说明和警告。原书使用的插件、自定义样式和重定向可结合原配置逐项复核。在 Git 仓库里，用 `git status --short` 查看新文件，用 `git diff` 查看已纳入版本管理的章节有哪些改动。

[模板标签转换示例](../manual/zh/guide/migrating-from-gitbook.md) · [构建书稿](build_zh.md) · [检查项目](validate_zh.md)
