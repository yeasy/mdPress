# 用 mdPress 发布已有的 GitBook 书稿

[English](MIGRATION_FROM_GITBOOK.md)

## 先预览原书

mdPress 可以直接发布 GitBook 或 HonKit 项目。在包含 `book.json`、Git Sync 配置文件 `.gitbook.yaml` 或 `SUMMARY.md` 的目录中运行以下命令。预览输出请选择一个新目录，以便保留原先发布的网站。

```sh
mdpress serve --open --output ../mdpress-preview
```

在浏览器里核对章节顺序，打开有图片的页面，再试一个跨章节链接。看完后回到终端按 Ctrl+C。如果效果符合预期，可以继续维护原来的 Markdown 书稿。需要导出单文件 HTML 时，运行 `mdpress build --format html --output ../handbook.html`。[安装 mdPress](manual/zh/getting-started/installation.md) · [选择发布格式](manual/zh/guide/output-formats.md)

## 转换 GitBook 专用写法

如果正文用到了 GitBook 的提示框、选项卡或代码标签，可以先查看哪些文件需要修改。

```sh
mdpress migrate --dry-run
```

终端会列出预计新建或修改的文件，并提示哪些配置或插件需要人工处理。保存好项目副本后，再执行迁移，用 Git 核对改动，然后构建成品。[迁移步骤与转换示例](manual/zh/guide/migrating-from-gitbook.md) · [命令参考](commands/migrate_zh.md)
