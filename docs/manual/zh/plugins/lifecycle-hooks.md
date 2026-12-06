# 生命周期钩子详解

协议里有七个阶段名。**其中五个会在 `mdpress build` 期间触发，三个会在
`mdpress serve` 期间触发。** 能改变输出的阶段有三个。

本页写清楚每个阶段到底给你什么，免得靠试错去发现答案。线上格式见
[插件 API 参考](./api.md)。

## 哪些会触发，各自能做什么

| 阶段 | `build` 中触发 | `serve` 中触发 | `content` 负载 | 返回的 `content` 是否生效 |
| --- | --- | --- | --- | --- |
| `before_build` | 一次 | 否 | 空 | 否 |
| `after_parse` | 每章一次 | 每次重建、每章一次 | 该章渲染后的 HTML | **是** |
| `before_render` | 一次 | 否 | 封面页 HTML（没有封面时为空） | **是**——成为所有格式的封面 |
| `after_render` | 每个 `html` / `pdf` 输出一次 | 否 | 该格式的完整 HTML 文档 | **是**——写出或打印的就是它 |
| `after_build` | 每个写出的格式一次 | 否 | 空 | 否 |
| `before_serve` | 否 | 一次，开始响应请求之前 | 空 | 否 |
| `after_serve` | 否 | 一次，服务器停止时 | 空 | 否 |

动手之前有三条结论值得先记住：

1. **能修改书籍内容的阶段有三个：`after_parse`、`before_render` 和
   `after_render`。** `after_parse` 改某一章，`before_render` 改封面，
   `after_render` 改最终的 HTML 或 PDF 文档。在其他任何阶段，你在 `content` 里返
   回的值会被读取然后丢弃。
2. **`after_render` 只看得到单文档格式。** 它只为 `html` 和 `pdf` 触发：site、
   EPUB 和 Typst 输出从不经过它。要让所有格式都看到的改动，放在 `after_parse` 里
   做（封面则放在 `before_render`）。
3. **`serve` 派发的阶段更少。** 每次重建派发 `after_parse`，另外 `before_serve`
   和 `after_serve` 各派发一次。`before_render`、`after_render`、`after_build` 在
   `serve` 中从不触发。

其余阶段作为*副作用*钩子仍然有用：进程确实会跑起来，所以它可以写文件、调用 API
或者大声报错。它只是没法把内容交回来。

## 构建时序

```
mdpress build
  │
  ├─ 加载 book.yaml、主题、插件      ← 插件在这里被探测（也就是被执行！）
  │
  ├─ [before_build]                 content: ""
  │
  ├─ 把每一章解析成 HTML
  │    └─ [after_parse]  每章一次     content: 章节 HTML  → 可替换
  │
  ├─ 生成封面 + 目录
  ├─ [before_render]                content: 封面 HTML  → 可替换
  │
  ├─ 并行写出所有请求的格式
  │    ├─ html：组装 ─ [after_render]  content: 完整 HTML → 可替换 ─ 写出
  │    ├─ pdf： 组装 ─ [after_render]  content: 完整 HTML → 可替换 ─ 打印
  │    └─ epub、site、typst：照常写出，不经过 after_render
  │
  └─ [after_build]  每种格式一次      content: ""  带 output_format、output_path
```

`before_render` 是**每次构建触发一次**，不管请求了多少种格式：封面只有一份，所有
格式共用。`after_render` 和 `after_build` 则是**每种格式一次**——`--format
html,pdf,epub` 会派发两次 `after_render`（`output_format` 先 `html` 后 `pdf`，也
可能反过来）和三次 `after_build`。如果没有请求 `html` 或 `pdf` 输出，
`after_render` 根本不会触发。

各格式是并行构建的，但钩子调用不是：mdPress 同一时刻只发出一个调用，所以插件不会
和自己同时运行。不要依赖 `html` 与 `pdf` 两次调用的先后顺序。

## 预览时序

```
mdpress serve
  │
  ├─ 加载 book.yaml、主题
  ├─ 首次构建站点                    ← 插件在这里被探测（也就是被执行！）
  │    └─ [after_parse]  每章一次
  ├─ 加载 serve 用的插件集合          ← 再探测一次；一直保留到 serve 退出
  ├─ [before_serve]                 content: ""
  ├─ 开始响应请求
  │
  ├─ 每次文件变更                    ← 每次重建都会重新加载插件
  │    └─ [after_parse]  每章一次
  │
  └─ 服务器停止（包括 Ctrl-C）
       └─ [after_serve]             content: ""
```

`mdpress serve` 重建时只会重新跑章节流水线，所以 `after_parse` 是重建唯一派发的
钩子。在 `before_render`、`after_render` 或 `after_build` 里干活的插件会表现为
"开发模式下不生效"——原因就在这里。

`before_serve` 和 `after_serve` 发给的是 `serve` 在首次构建之后加载一次的插件集合，
信任规则与构建相同：远程项目的插件只有传了 `--allow-plugins` 才会运行。

## `before_build`

一次性触发，发生在 `book.yaml` 与主题加载完成之后、任何章节被解析之前。

请求：`phase` 是 `before_build`；`content`、`chapter_file`、`output_path` 和
`output_format` 都为空；`config` 是你的设置。

适合：前置检查（API key 在不在？转换器装了没？）、清理插件自己的临时目录、记录构
建开始时间。

不适合：任何需要改变构建行为的事。没有配置写回通道——mdPress 早已加载完配置，而
你返回的 `content` 会被忽略。

```bash
#!/bin/sh
# preflight —— 没有 API token 就拒绝构建。
case "$1" in
  --mdpress-info)  echo '{"version":"1.0.0","description":"Checks build prerequisites."}'; exit 0 ;;
  --mdpress-hooks) echo '["before_build"]'; exit 0 ;;
esac

cat > /dev/null   # 把请求读空；这里用不上

if [ -z "$DOCS_API_TOKEN" ]; then
  echo '{"error":"DOCS_API_TOKEN is not set"}'
else
  echo '{}'
fi
```

上报 `error` 只会产生一条警告，**不会**中止构建——见
[失败处理](./api.md#失败处理)。

## `after_parse`

每章触发一次，就在该章的 Markdown 转成 HTML 之后、标题/图/表被登记进交叉引用之
前。所以你注入的内容会像手写内容一样参与编号。

请求：`content` 是该章的 HTML，`chapter_file` 是它的源文件路径，
`chapter_index` 是它在扁平化章节列表中从 0 开始的序号。

内容类工作都在这个阶段做：注入横幅、改写元素、统计字数、校验结构。

```python
#!/usr/bin/env python3
"""reading-time —— 为每一章加上预计阅读时间。"""
import json
import re
import sys

TAGS = re.compile(r"<[^>]+>")

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Prepends an estimated reading time."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_parse"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

wpm = req.get("config", {}).get("words_per_minute", 200)
words = len(TAGS.sub(" ", req.get("content", "")).split())
minutes = max(1, round(words / wpm))

banner = f'<p class="reading-time">{minutes} min read</p>\n'
json.dump({"content": banner + req.get("content", "")}, sys.stdout)
```

记住 `content` 是 **HTML，不是 Markdown**——转换早就完成了。去搜 `## ` 或者
`[text](link)` 的插件什么也搜不到。

返回 `"content": ""`（或干脆省略该键）表示保持该章不变，只读型插件就该这么写。

### 中断插件链

设置 `"stop": true` 可以跳过在你之后声明的、订阅了同一阶段的所有插件：

```json
{"content": "<p>…</p>", "stop": true}
```

该章会保留你返回的内容，后续插件对这一章不再运行。`stop` 不影响其他阶段，也不影
响其他章节。

## `before_render`

一次性触发，发生在所有章节解析完成、封面和目录生成之后，任何输出文档组装之前。

请求：`content` 是**封面页 HTML**——既不是某一章，也不是整篇文档。书没有封面时
（`output.cover: false`）它为空。`chapter_file`、`output_path` 和
`output_format` 都为空。

返回非空的 `content`，它就会**成为封面**，用于所有带封面的格式——html、pdf、
epub、site、typst 拿到的都是同一份替换后的封面。返回 `""`（或省略该键）则保留
mdPress 生成的封面。

适合：在封面上盖构建日期、版本号或"草稿"横幅，换上一张手工制作的封面页。

## `after_render`

每个单文档格式触发一次——只有 `html` 和 `pdf`——发生在该格式的完整 HTML 文档组装
完成之后、写出或交给 Chrome 打印之前。

请求：`content` 是该格式的**完整 HTML 文档**，`output_format` 说明是哪一种
（`html` 或 `pdf`）。`chapter_file` 和 `output_path` 为空。

返回非空的 `content`，写出（`html`）或打印（`pdf`）的就是它。什么都不返回则文档保
持原样。

适合：注入 SEO 或 `<meta>` 标签、加水印、插入统计代码。

```python
#!/usr/bin/env python3
"""seo-meta —— 给单页 HTML 加上 meta description。"""
import html
import json
import sys

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Adds a meta description to the HTML output."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_render"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

if req.get("output_format") != "html":         # PDF 保持不动
    json.dump({}, sys.stdout)
    sys.exit(0)

desc = html.escape(req.get("config", {}).get("description", ""), quote=True)
tag = f'<meta name="description" content="{desc}">\n'
json.dump({"content": req["content"].replace("</head>", tag + "</head>", 1)}, sys.stdout)
```

文档就是整本书，所以请求可能很大；常规的输出上限和 30 秒超时照样适用（见
[钩子调用](./api.md#钩子调用)）。site、EPUB 和 Typst 输出从不进入这个阶段。

## `after_build`

所有请求的格式都写入磁盘之后触发——**每种格式一次**。只要有一种格式失败，构建就会
失败，`after_build` 也不会触发。

请求：`output_format` 是格式名（`pdf`、`html`、`epub`、`site` 或 `typst`），
`output_path` 是写出的位置：就是那个文件本身，`site` 则是站点目录。Typst 写出的
是 `<name>-typst.pdf`，所以请判断 `output_format`，不要看扩展名。`content` 和
`chapter_file` 为空，返回的 `content` 会被忽略。

适合：上传产物、发送通知、在输出旁边生成报告。

```yaml
plugins:
  - name: publish
    path: ./plugins/publish
    config:
      drop_dir: /srv/books
```

```python
#!/usr/bin/env python3
"""notify —— 构建结束后把 PDF 复制到某处。"""
import json
import shutil
import sys

if len(sys.argv) > 1:
    if sys.argv[1] == "--mdpress-info":
        json.dump({"version": "1.0.0",
                   "description": "Copies the built PDF to a drop directory."}, sys.stdout)
        sys.exit(0)
    if sys.argv[1] == "--mdpress-hooks":
        json.dump(["after_build"], sys.stdout)
        sys.exit(0)

req = json.load(sys.stdin)

if req.get("output_format") != "pdf":           # 每种格式各调用一次
    json.dump({}, sys.stdout)
    sys.exit(0)

try:
    shutil.copy(req["output_path"], req["config"]["drop_dir"])
except Exception as exc:                       # 会显示为一条构建警告
    json.dump({"error": f"publish failed: {exc}"}, sys.stdout)
else:
    json.dump({}, sys.stdout)
```

## `before_serve`

在 `mdpress serve` 中触发一次，发生在首次构建站点之后、服务器开始响应请求之前。
`content` 为空，返回的 `content` 会被忽略。

适合：预热缓存、启动辅助进程、打印一条提示。失败只是一条警告，服务器照常启动。

## `after_serve`

`mdpress serve` 停止时触发一次——按 Ctrl-C 停止也算。这个阶段最多有一分钟时间收
尾，插件不会被让服务器停下的同一个中断一并杀掉。`content` 为空，返回的 `content`
会被忽略。

适合：停掉 `before_serve` 启动的东西、清理临时文件。

这两个 serve 阶段在重建时都不会触发。需要响应每次重建的话，用 `after_parse`——它
在首次渲染和每次重建时都会触发；但要记得它是每章触发一次，"每次重建只做一次"的工
作得自己加个判断。

## 如何选择阶段

| 你想…… | 用 |
| --- | --- |
| 改变读者看到的内容（所有格式） | `after_parse` |
| 校验内容并给出警告 | `after_parse` |
| 在干活之前检查前置条件 | `before_build` |
| 修改封面或在封面上盖章 | `before_render` |
| 给 HTML / PDF 加 meta 标签、水印或统计代码 | `after_render` |
| 构建完成后发布、通知或归档 | `after_build` |
| 在 `mdpress serve` 前后做准备与收尾 | `before_serve` / `after_serve` |
| 响应实时预览的重建 | `after_parse` |

只订阅你真正会用的阶段。`--mdpress-hooks` 调用失败的插件会被订阅到全部七个阶段，
意味着每章一次进程启动，外加 `before_build`、`before_render`、每个 `html` /
`pdf` 输出一次 `after_render`、每种格式一次 `after_build`——一次 `html,pdf` 构建
就多出六次——以及每次 `mdpress serve` 启动和停止时各一次，全是白跑。

请求与响应的精确 schema 见[插件 API 参考](./api.md)，完整演练见
[编写插件](./building-a-plugin.md)。
