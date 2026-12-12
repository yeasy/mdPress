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
| `--force` | 关闭 | 允许使用非空目录。写入前会检查书稿文件是否重名，保留已有的 `.gitignore`。 |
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
mdpress serve --edit --open my-book
```

点击示例书前言中的句子即可修改。如果是空白书稿，把命令里的 `my-book` 换成 `my-draft`，打开后点击 **开始写作**。停笔片刻，正文会自动保存到 `chapter.md`，点击 **返回预览** 即可查看排版。

按 Ctrl+C 停止预览。发布前在书稿目录运行 `mdpress validate --strict` 可检查是否遗漏章节。

## 注意事项

为已有 Markdown 文件生成 `book.yaml`，请在书稿目录运行 [`mdpress init`](init_zh.md)。
