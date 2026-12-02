# `mdpress quickstart`

[English](quickstart.md)

## 作用

第一次使用 mdPress，可以创建一本示例书来体验，也可以从只有一章的空白书稿开始。

## 语法

```bash
mdpress quickstart [directory] [flags]
```

## 位置参数

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `[directory]` | 否 | 目标目录，默认是 `my-book`。 |

## 命令参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--lang <语言>` | `en-US` | 选择新书稿的语言，可选英语（`en-US`）或中文（`zh-CN`）。 |
| `--blank` | 关闭 | 创建 `book.yaml`、`.gitignore` 和只含章节标题的 `chapter.md`。 |
| `--force` | 关闭 | 允许使用非空目录。要创建的文件已存在时命令会停止，已有 `.gitignore` 会保留。 |
| `-v, --verbose` | 关闭 | 输出详细日志。 |
| `-q, --quiet` | 关闭 | 省略日志，仍显示创建结果。 |

## 会创建什么

示例书包含以下文件。

- `book.yaml`
- `README.md`
- `preface.md`
- `chapter01/README.md`
- `chapter02/README.md`
- `chapter03/README.md`
- `images/README.md`
- `.gitignore`（忽略构建产物：`_book/`、`*_site/`、`*.pdf`、`*.html`、`*.epub`）

## 示例

```bash
# 体验中文示例书
mdpress quickstart my-book --lang zh-CN

# 从 chapter.md 开始写自己的书稿
mdpress quickstart my-draft --blank --lang zh-CN
```

## 推荐后续命令

```bash
cd my-book
mdpress serve --edit --open
```

示例书可以从 `preface.md` 开始编辑，空白书稿则从 `chapter.md` 开始写。按 Ctrl+C 停止预览。发布前运行 `mdpress validate --strict` 可检查是否遗漏章节。

## 注意事项

为已有 Markdown 文件生成 `book.yaml`，请在书稿目录运行 [`mdpress init`](init_zh.md)。
