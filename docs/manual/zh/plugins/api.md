# 插件 API 参考

mdPress 插件就是**任意一个可执行文件**。没有 SDK，没有动态库，也没有插件清单
文件。mdPress 与插件之间的全部交流，就是运行它并通过 stdin/stdout 交换一个
JSON 文档。

本页是该协议的规范说明，与 `internal/plugin/external.go` 保持一致；参考实现是
[`examples/plugins/word-count`](https://github.com/yeasy/mdpress/tree/main/examples/plugins/word-count)。

> **插件就是任意代码。** 在 `book.yaml` 里声明一个插件，意味着 mdPress 会在你的
> 机器上执行那个文件。构建别人的项目之前请先读[信任模型](#信任模型)。

## 声明插件

```yaml
plugins:
  - name: reading-time
    path: ./plugins/reading-time
    config:
      words_per_minute: 200
```

| 键 | 必填 | 含义 |
| --- | --- | --- |
| `name` | 是 | 出现在日志和 `mdpress doctor` 输出中的标识符。 |
| `path` | 是 | 可执行文件路径，**相对于 `book.yaml`**。 |
| `config` | 否 | 任意 YAML 映射，每次调用都原样传给插件。 |

这三个键就是全部 schema。`command:`、`hooks:`、`enabled:` 都不被识别——写
`command:` 会让该条目以 *"is missing the required 'path' field"* 失败，其他多余
的键会产生一条 *"unknown key in config file"* 警告并被忽略。插件自己选择要订阅
的阶段（见[能力探测](#能力探测)），`book.yaml` 无法对其过滤。

加载插件时强制执行的路径规则：

- 绝对路径直接拒绝：*"absolute paths are not allowed; use a path relative to the
  project directory"*。
- 解析后落在项目目录之外的相对路径（`../mdpress`，或指向树外的符号链接）同样
  被拒绝。
- 在非 Windows 系统上，文件必须带有可执行位。
- 在 Windows 上，不带扩展名的路径还会尝试 `PATHEXT` 中的后缀。

每个条目单独加载，没通过这些检查（或缺少 `name`、`path`）的每一项都会各有一条警告。只要有
一项失败，**构建就会停止**，因为缺了这个插件发布，会悄悄漏掉它要添加的内容：

```
WARN plugin failed to load: plugin executable not found at ".../does-not-exist": file does not exist (plugin: missing)
Error: initialize build: plugin "missing" failed to load (see the warnings above): fix the path or program under plugins: in book.yaml, or remove the entry, or build with --no-plugins to skip every plugin
```

`mdpress serve` 同样会停止；它没有 `--no-plugins`，请修正或删除该条目。

插件按声明顺序运行。

## 能力探测

加载插件时，mdPress 会分别带一个标志运行它两次。两次调用的超时都是 **5 秒**，
stdout 上限为 1 MB。

### `--mdpress-info`

```console
$ ./plugins/reading-time --mdpress-info
{"version":"1.0.0","description":"Prepends an estimated reading time to each chapter."}
```

`version` 和 `description` 只是展示用，出现在 `mdpress doctor --verbose` 里。
可选的布尔字段 `persistent` 用于启用[常驻模式](#常驻模式)：

```
✓ Plugin "reading-time" responds (version 1.0.0, 1 hook(s), one process per hook call)
```

如果调用失败、超时或没有输出 JSON，mdPress 会回退到版本 `0.1.0` 和空描述。

### `--mdpress-hooks`

```console
$ ./plugins/reading-time --mdpress-hooks
["after_parse"]
```

一个由阶段名组成的 JSON 数组。插件只会在它列出的阶段被调用。如果调用失败或没有
输出 JSON 数组，mdPress 会把该插件订阅到**全部七个**阶段，于是它被执行的次数会
远超预期。

两个标志都不回答不会导致失败，但 `mdpress doctor` 会点名：

```
⚠ Plugin "doc-protocol" does not speak the mdpress plugin protocol
  (no valid --mdpress-info or --mdpress-hooks response)
```

## 钩子调用

每次触发钩子，mdPress 都会**新起一个进程**（不带任何参数），向它的 stdin 写入一
个 JSON 对象并关闭 stdin，然后从它的 stdout 读取一个 JSON 对象。插件处理完后应
当自行退出。

因为每次调用都是新进程，插件**无法在钩子之间用内存保存状态**——除非启用了
[常驻模式](#常驻模式)。否则需要跨章节累积任何东西，就写到文件里。

单次调用的超时是 **30 秒**。stdout 的上限是 10 MB（章节特别大时为请求大小的两倍），
stderr 的上限是 10 MB。超出上限的输出不会被使用，钩子会以 `plugin output exceeded
10 MB` 失败。

插件继承 mdPress 启动时所在的工作目录，以及 mdPress 的**全部环境变量**，包括其中的
任何密钥（`GITHUB_TOKEN`、云服务凭据、`HTTPS_PROXY` 等）。mdPress 不会额外添加变量。

### 请求

```json
{
  "phase": "after_parse",
  "content": "<h1 id=\"introduction\">Introduction</h1>\n<p>Hello…</p>",
  "chapter_index": 0,
  "chapter_file": "chapters/01-intro.md",
  "output_path": "",
  "output_format": "",
  "config": { "words_per_minute": 200 },
  "metadata": {}
}
```

八个键始终存在。它们实际携带的内容：

| 字段 | 类型 | 取值 |
| --- | --- | --- |
| `phase` | string | 阶段名，例如 `after_parse`。 |
| `content` | string | 该阶段的负载——见[生命周期钩子](./lifecycle-hooks.md)。`after_parse` 中是章节 HTML，`before_render` 中是封面 HTML，`after_render` 中是完整文档；其余阶段为空。 |
| `chapter_index` | number | 从 0 开始的章节序号。只在 `after_parse` 有意义，其他阶段一律是 `0`。 |
| `chapter_file` | string | 章节源文件路径。只在 `after_parse` 设置。 |
| `output_path` | string | 仅在 `after_build` 中设置：写出的文件，`site` 则是站点目录。其余阶段为空。 |
| `output_format` | string | 在 `after_render`（`html` 或 `pdf`）和 `after_build`（`pdf`、`html`、`epub`、`site` 或 `typst`）中设置。其余阶段为空。 |
| `config` | object | `book.yaml` 里的 `config:` 映射，或 `{}`。 |
| `metadata` | object | **目前始终为空。** 响应里没有任何写回它的途径。 |

请求里没有书名、作者、主题、章节列表和输出目录。需要项目元数据的插件得自己去读
`book.yaml`。

### 响应

```json
{
  "content": "<p class=\"reading-time\">3 min read</p>\n<h1>…</h1>",
  "stop": false,
  "error": ""
}
```

| 字段 | 类型 | 效果 |
| --- | --- | --- |
| `content` | string | 替换负载——**但仅在 `after_parse`、`before_render` 和 `after_render` 生效**，其余阶段会忽略。空字符串或省略该键表示"保持内容不变"。 |
| `stop` | bool | 跳过该阶段中后续的插件。 |
| `error` | string | 非空表示插件失败，见[失败处理](#失败处理)。 |

这三个字段就是响应的全部 schema。`status`、`action`、`modified_content`、
`content_type`、`metadata`、`data`、`warnings`、`errors` **都不属于本协议**：只
由这些键组成的响应能被正常解析，被读作"没有变化"，于是插件静默地什么也没做。

什么都不输出也是合法的，同样表示"没有变化"。

## 常驻模式

每个钩子启动一个进程，对编译型插件来说很便宜，但对解释型语言会累积成可观的开销：
一本 300 章的书配一个 `after_parse` 插件，就要启动 300 次 Python 或 Node。如果插件
对 `--mdpress-info` 的回答里包含 `"persistent": true`，mdPress 会在它的钩子第一次
触发时以 `plugin --mdpress-persistent` 的方式**只启动一次**，之后每个请求写成
stdin 上的一行，每个响应从 stdout 读取一行（换行分隔的 JSON，请求和响应对象与上文
完全相同；空行表示"没有变化"）。构建结束时，mdPress 关闭插件的 stdin，给它 2 秒
退出，超时则强制结束。

```python
#!/usr/bin/env python3
import json, sys

if sys.argv[1:] == ["--mdpress-info"]:
    print(json.dumps({"version": "1.0.0", "persistent": True}))
elif sys.argv[1:] == ["--mdpress-hooks"]:
    print(json.dumps(["after_parse"]))
elif sys.argv[1:] == ["--mdpress-persistent"]:
    for line in sys.stdin:
        req = json.loads(line)
        print(json.dumps({"content": req["content"]}), flush=True)
```

每写完一个响应都要刷新 stdout，否则 mdPress 会一直等待仍在缓冲区里的回答。30 秒
超时和输出上限对每个响应分别生效。超时、崩溃或格式错误的行会像其他钩子失败一样被
报告，进程被结束，下一个钩子会启动新的进程。因此内存里只适合放缓存：不要假设同一个
进程能看到一次构建的所有章节。

## 失败处理

插件在运行钩子时失败只会产生一条**警告**。它不会让构建失败，也不会改变退出码。
（插件无法*加载*则会让构建失败，见[声明插件](#声明插件)。）

| 情况 | mdPress 的处理 |
| --- | --- |
| 非零退出 | `WARN … plugin exited with error: exit status 1`——stderr 会附在消息后面。 |
| 响应里设置了 `"error"` | `WARN … plugin "name" reported error: <文本>` |
| 响应不是合法 JSON | `WARN … failed to parse plugin response`，附前 200 个字符。 |
| stdout 超出上限 | `WARN … plugin output exceeded 10 MB and was discarded` |
| 超时（30 秒） | 进程和它启动的程序都被杀掉（Windows 上只有进程本身），并按上面的方式报告失败。 |

一次失败会结束该阶段的插件链：在失败插件之后声明的插件不会为这个阶段运行，该阶段
保留它开始时的内容——链上更早的插件已经做出的修改也一并丢弃，所以改到一半的结果
不会进入输出。之后构建继续进入下一个阶段。

**成功调用的 stderr 会被丢弃。** 它只在进程非零退出时才被展示，所以 stderr 是崩
溃报告通道，不是日志通道。想要可见的运行日志，插件应该自己写文件。

## 信任模型

插件是 mdPress 在 `build` 和 `serve` 期间执行的可执行文件——包括加载时用于
`--mdpress-info` / `--mdpress-hooks` 探测的那两次执行。因此打开一个项目就等于运
行了这个项目自带的代码。

- **本地来源始终会运行它们的插件。** `mdpress build --no-plugins` 可在单次构建中
  跳过它们；`serve` 没有这个开关。不信任某个目录，就不要打开它。
- **远程来源默认拒绝运行插件**，除非你显式选择启用：

  ```bash
  mdpress build https://github.com/owner/repo --allow-plugins
  ```

  不加这个标志会得到 `Refusing to run N plugin(s) from a remote project; pass
  --allow-plugins to trust and execute them.`，构建会在不加载插件的情况下继续。
  `--allow-plugins` 在 `build` 和 `serve` 上都有，且**对本地项目没有任何影响**
  ——本地项目本来就被视为可信。

[声明插件](#声明插件)里的收敛规则（禁止绝对路径、不得跳出项目目录）限制的是
*哪个文件*会被运行，而不是*它能做什么*。插件以你的完整用户权限运行，并能看到
`mdpress` 进程的所有环境变量，因此不要在构建不可信项目的 shell 里导出凭据。

## 参考实现

[`examples/plugins/word-count`](https://github.com/yeasy/mdpress/tree/main/examples/plugins/word-count)
是一个完整的 Go 插件，实现了两个探测标志和 `after_parse` 钩子：

```bash
go build -o plugins/word-count ./examples/plugins/word-count
```

```yaml
plugins:
  - name: word-count
    path: ./plugins/word-count
    config:
      warn_threshold: 500
```

分步教程见[编写插件](./building-a-plugin.md)，各阶段实际能做什么见[生命周期钩子](./lifecycle-hooks.md)。
