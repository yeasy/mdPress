# 组织大型书稿

章节多了以后，可以让文件名保持稳定，用目录安排阅读顺序。这样，即使要把某一章移到前面，或把侧栏里的章节名称改短，也无需重命名文件，其他章节指向它的链接仍然有效。

## 用一份目录安排全书

以下面的运维手册为例。全书从导言开始，接着介绍备份与恢复两个操作。`operations/README.md` 是这部分的引言，截图放在共用的资源目录里。

```text
handbook/
├── book.yaml
├── SUMMARY.md
├── README.md
├── operations/
│   ├── README.md
│   ├── backup.md
│   └── restore.md
└── assets/
    └── restore.png
```

在 `book.yaml` 中填写书名、作者和语言。配置中没有列出 `chapters` 时，mdPress 会读取 `SUMMARY.md` 来确定章节顺序。

```yaml
book:
  title: "运维手册"
  author: "运维团队"
  language: "zh-CN"
```

在 `SUMMARY.md` 中写入以下目录。这里的路径从书稿根目录算起，每向右缩进两个空格，就表示下一层章节。

```markdown
# 目录

- [导言](README.md)
- [日常运维](operations/README.md)
  - [备份系统](operations/backup.md)
  - [从备份恢复](operations/restore.md)
```

如果你原本就在 `book.yaml` 里维护目录，可以在 `chapters` 下列出相同的章节，并用 `sections` 列出“日常运维”的两个子章节。明确配置了章节清单后，mdPress 会优先使用这份清单。发布印刷版时，可通过 `output.toc_max_depth` 决定 PDF 目录显示到第几层。[书稿配置](../getting-started/configuration.md)

## 链接到章节、小节或图片

正文中的相对路径以当前 Markdown 文件所在的目录为起点。在 `operations/backup.md` 中，可以给“核对备份”这个标题指定固定的标识符。以后改了标题文字，引用它的链接仍然有效。

```markdown
# 备份系统

## 核对备份 {#verify-backup}

记录最近一次成功备份的日期。
```

在 `operations/restore.md` 中直接链接到这一步。两篇文稿放在同一个目录，取用截图则要先回到上一级目录。

```markdown
# 从备份恢复

开始恢复前，请先[核对备份](backup.md#verify-backup)。

![恢复窗口中选中了要使用的备份日期](../assets/restore.png)
```

如果一章里有几项操作，读者经常需要单独查阅或引用，就可以考虑拆成几章。移动已有文件时，记得一起修改目录中的路径、其他章节指向它的链接，以及它正文里用到的相对路径。

## 移动章节后检查整本书

在 `handbook/` 目录中运行以下命令。

```sh
mdpress validate --strict
mdpress build --format site
```

检查内容包括章节清单、本地链接、标题锚点和图片。按上面的配置生成网站后，打开 `_book/index.html`，进入“从备份恢复”一章，确认链接能跳到“核对备份”小节，并检查截图是否正常显示。多人合写一本书时，可以在章节或目录变更后，用持续集成任务运行同样的检查。[持续集成与部署](ci-cd.md) · [构建性能](performance.md)
