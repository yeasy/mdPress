# 构建性能

即使整本书的章节都能从缓存中读取，PDF 仍要分页，网站仍要生成。想知道哪一步值得优化，可以在实际发布所用的机器上，用自己的书稿和目标格式做一次对比。

## 对比首次构建与再次构建

在书稿目录中，选一个全新、空的目录存放缓存，然后连续运行两次相同的构建命令。

```sh
mdpress build --format html --cache-dir .mdpress-timing
mdpress build --format html --cache-dir .mdpress-timing
mdpress cache info --cache-dir .mdpress-timing
```

查看每次构建结束时显示的耗时。第一次运行会写入缓存，第二次可以复用已解析的章节。接下来改一段正文，保存后再构建一次，看看日常改稿需要多久。如果主要发布印刷版，换一个空缓存目录，用 `--format pdf` 做同样的对比。几次测量应使用同一台机器、同一份书稿和同一版本的 mdPress。

mdPress 默认并行解析章节，最多同时处理八个。章节内容和解析设置没有变化时，可以复用上次的解析结果。生成最终文件时，仍要组装全书并完成目标格式所需的排版，所以单凭章节数量很难估计构建时间。

## 查看和管理缓存

运行 `mdpress cache info` 可查看缓存的位置、条目数和磁盘用量。默认位置是操作系统为当前用户提供的缓存目录下的 `mdpress` 子目录。如果系统无法提供用户缓存目录，mdPress 会尝试使用临时目录。运行时缓存须由当前用户独占。

| 想做什么 | 命令或设置 |
| --- | --- |
| 查看默认缓存 | `mdpress cache info` |
| 对比停用缓存时的构建结果 | `mdpress build --format html --no-cache` |
| 清理刚才计时用的缓存 | `mdpress cache clear --cache-dir .mdpress-timing` |
| 在持续集成任务之间复用缓存 | 将 `MDPRESS_CACHE_DIR` 设为专用目录，并将任务中恢复和保存缓存的位置都设为这个目录。 |

怀疑缓存导致结果没有更新时，可以先加 `--no-cache` 构建一次。原有缓存会保留，下次仍可使用。

## 按用途选择构建格式

- **写作时预览**可以用 `mdpress serve --open`。保存章节后，浏览器会自动更新。用完后在终端按 Ctrl+C 即可停止预览。
- **检查印刷效果**可以安装 Chrome 或 Chromium，运行 `mdpress build --format pdf`。如需用 Typst 排版，请先安装 Typst 命令行工具，再指定 `--format typst`。选用哪一种，可以用自己的书稿比较分页、图表和构建耗时。
- **正式发布**时，一条命令可以生成多种格式，例如 `mdpress build --format site,epub`。在同一次构建中，各格式可共用章节解析结果。

如果书里截图很多，可以先挑一章，把其中的图片缩小到仍能看清文字标注的尺寸，比较导出文件的大小，并检查成品中的清晰度，再决定是否调整其他章节。[输出格式](../guide/output-formats.md) · [持续集成与部署](ci-cd.md)
