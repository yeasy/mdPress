# Markdown 扩展

在 Markdown 章节中可以直接写公式、图表、脚注和交叉引用。下面的示例都可以复制到书稿中。

## KaTeX 数学表达式

用 LaTeX 语法写公式，mdPress 会在构建时排版。阅读网站、单文件 HTML 或 EPUB 时，无需下载公式库或运行 JavaScript。用 Chromium 导出 PDF 时也采用 KaTeX 排版。Typst 生成 PDF 时使用自己的排版工具，支持部分 LaTeX 语法。[输出格式](output-formats.md)

### 行内公式

在句子中，用一对 `$` 括起公式。

```markdown
一元二次方程的一般形式是 $ax^2 + bx + c = 0$，其中 $a \ne 0$。

质能方程为 $E = mc^2$。

从 $1$ 到 $n$ 的整数之和是 $\frac{n(n+1)}{2}$。
```

### 独立成行的公式

公式需要单独成行时，用 `$$` 括起整个表达式，并与前后正文用空行隔开。

```markdown
勾股定理：

$$a^2 + b^2 = c^2$$

半径为 $r$ 的圆，其面积为

$$A = \pi r^2$$
```

语言标为 `math` 的代码块（GitHub、GitLab 的写法）同样按独立成行的公式排版，所有输出格式都一样：

````markdown
```math
\sum_{i=1}^{n} i = \frac{n(n+1)}{2}
```
````

### 积分、导数和矩阵

下面分别是积分、导数和矩阵乘法的写法。

```markdown
$$\int_0^\infty e^{-x^2} dx = \frac{\sqrt{\pi}}{2}$$

$$f'(x) = \lim_{h \to 0} \frac{f(x+h) - f(x)}{h}$$

$$\begin{pmatrix} a & b \\ c & d \end{pmatrix} \begin{pmatrix} x \\ y \end{pmatrix} = \begin{pmatrix} ax + by \\ cx + dy \end{pmatrix}$$
```

### 公式排版建议

简短的变量或表达式可以放在句中。较长的推导适合独立成行，在公式前交代符号的含义。用 `mdpress serve` 预览排版，如果要出版 PDF 或 EPUB，也请打开相应的成品检查。

## Mermaid 图表

使用 Mermaid 语法创建流程图、序列图、状态图等。

### 流程图

下面是一个带两个分支的流程图。

````markdown
```mermaid
flowchart TD
    A[开始] --> B{决策}
    B -->|是| C[流程 A]
    B -->|否| D[流程 B]
    C --> E[结束]
    D --> E
```
````

### 序列图

显示系统或参与者之间的交互：

````markdown
```mermaid
sequenceDiagram
    actor 用户
    用户->>浏览器: 点击按钮
    浏览器->>服务器: 发送请求
    服务器->>数据库: 查询数据
    数据库-->>服务器: 返回结果
    服务器-->>浏览器: 发送响应
    浏览器-->>用户: 显示结果
```
````

### 状态图

文档化状态机和工作流：

````markdown
```mermaid
stateDiagram-v2
    [*] --> 空闲
    空闲 --> 加载: 用户点击
    加载 --> 准备: 数据已加载
    准备 --> 处理: 点击开始按钮
    处理 --> 完成: 完成
    完成 --> [*]
```
````

### 类图

模型化面向对象的系统：

````markdown
```mermaid
classDiagram
    class 动物 {
        -String 名称
        +String 获取名称()
        +void 设置名称(String)
    }
    class 狗 {
        +void 叫()
    }
    动物 <|-- 狗
```
````

### 甘特图

使用时间线可视化进行项目规划：

````markdown
```mermaid
gantt
    title 项目时间线
    section 设计
    线框图 :d1, 2026-03-01, 10d
    原型图 :d2, after d1, 10d
    section 开发
    前端 :d3, 2026-03-15, 20d
    后端 :d4, 2026-03-20, 25d
    section 测试
    质量保证 :d5, after d3, 10d
```
````

### 饼图

显示数据分布：

````markdown
```mermaid
pie title 浏览器市场份额
    "Chrome" : 65
    "Firefox" : 15
    "Safari" : 15
    "其他" : 5
```
````

### 图表如何绘制

构建时，mdPress 用 Chrome 或 Chromium 运行自带的 Mermaid，把支持的图表绘制成 SVG。网站、单文件 HTML、EPUB 和 PDF 都会包含这些已经画好的图，读者离线也能查看。绘制期间浏览器无法联网。mdPress 会缓存生成的 SVG，后续构建时可复用未改动的图。Mac App 则用 macOS 自带的 WebKit 绘制，同样不联网，因此不装 Chrome 也能把图嵌入书中。

支持在构建时绘制的类型包括流程图、时序图、类图、状态图、实体关系图、甘特图、饼图、Git 分支图、思维导图和时间线等。深色模式会把图表放在白底上，保留原有配色。

图表无法嵌入时，HTML 和网站可以在读者打开页面时从 jsDelivr CDN 加载 Mermaid，再尝试画图。EPUB 会保留图表源码。常见的情况有以下三种。

- **没有 Chrome。** 未安装 Chrome/Chromium 或无法启动时，构建时不绘制任何图表，构建会
  提示一次。安装 Chrome（或设置 `MDPRESS_CHROME_PATH`）即可嵌入。
- **Mermaid 拒绝的图表。** 构建会给出警告，指明章节、第几张图以及 Mermaid 的报错，例如
  `diagram 3 (flowchart): Parse error on line 2: … Expecting 'AMP', … got 'PS'`。
  `mdpress validate` 会报告同样的错误。
- **用户旅程图（journey）。** Mermaid 把它的标签绘制为 HTML，无法安全地内联，因此
  仍由浏览器绘制。

## PlantUML 图表

在代码块开头标注 `plantuml` 即可写图。配置好渲染工具后，mdPress 会把生成的 SVG 嵌入网站、单文件 HTML、EPUB 以及两种方式生成的 PDF。

````markdown
```plantuml
Alice -> Bob: 请求
Bob --> Alice: 响应
```
````

`@startuml` / `@enduml` 标记可以省略，缺少时 mdPress 会自动补上。PlantUML 自带的
标准库（`!include <C4/C4_Container>`）和内置主题（`!theme plain`）都可以使用。

### 本地渲染（默认）

图由运行构建的机器上安装的 PlantUML 绘制，源码不会离开这台机器。mdPress 依次查找：

1. `book.yaml` 中的 `plantuml.jar`，用 `java -jar` 运行
2. 环境变量 `PLANTUML_JAR`，用 `java -jar` 运行
3. `PATH` 上的 `plantuml` 命令

用包管理器安装 PlantUML（`brew install plantuml`、`apt install plantuml`），或者从
plantuml.com 下载 `plantuml.jar`（需要 Java；除序列图外的大多数图还需要 Graphviz）：

```yaml
plantuml:
  jar: tools/plantuml.jar   # 相对于 book.yaml
```

渲染结果会被缓存（见 `mdpress cache info`），之后的构建或 `mdpress serve` 重新加载时，
只有新增或改动过的图才需要再运行 PlantUML。

### 使用服务器渲染（需显式开启）

只有在你明确指定时才会使用 PlantUML 服务器。**服务器会收到书中每一张图的源码**，
所以非公开的书不要指向 plantuml.com 这类公共服务。使用服务器的私密做法是自己运行
一个，例如用 Docker：

```yaml
plantuml:
  server: http://localhost:8080   # docker run -p 8080:8080 plantuml/plantuml-server
```

允许使用 `localhost` 上的服务器；其他私有地址和链路本地地址会被拒绝，指向它们的
重定向也不会被跟随。设置了 `plantuml.server` 时，它优先于本地安装。

### 无法渲染时

既没有本地 PlantUML 也没有配置服务器时，每个代码块按普通代码块发布，`mdpress build`
为整本书只输出一条警告，给出图的数量以及安装 PlantUML 的方法。`mdpress validate` 和
`mdpress doctor` 会报告同样的内容。PlantUML 拒绝的图（语法错误）也会保留为代码块，
并单独给出一条警告，注明所在章节和 PlantUML 的报错信息。

### 安全

图的源码被视为不可信输入。可能读取文件、访问 URL 或读取环境变量的预处理指令会在渲染前
被替换为注释：引用路径或 URL 的 `!include`、`!includeurl`、`!import`、`!theme … from`、
`!define`、`!function`、`!procedure`、`!pragma`、`%getenv`、`%load_json` 等。条件和循环
（`!if`、`!foreach` 等）会保留。PlantUML 以 `SANDBOX` 安全配置运行，它返回的 SVG 在进入
书之前也会像其他内联 SVG 一样经过清理。

## 提示框(GFM Alerts)

在引用块第一行写上 GitHub 风格的提示标记，网站、单文件 HTML、EPUB 和两种 PDF 就会显示对应样式的提示框。

```markdown
> [!NOTE]
> 读者不应错过的补充信息。

> [!TIP]
> 做同一件事的更好方式。

> [!IMPORTANT]
> 不做就无法工作的必要条件。

> [!WARNING]
> 出错会浪费时间的操作。

> [!CAUTION]
> 出错会丢数据的操作。
```

五种提示框各有对应的图标、标题和颜色（Typst 生成的 PDF 不显示图标）。标题跟随书的语言，中文书依次显示「说明」「提示」「重要」「警告」「当心」。标记大小写均可，与正文可以写在相邻的引用行中，也可以在中间留一个空引用行。普通引用块保留原有排版。

在标记后面接着写，就能换成自己的标题：

```markdown
> [!TIP] 个人思考
> 微调是用特定领域的数据，让模型适应特定的任务。
```

这一行下面没有内容时，它仍是正文，标题用默认的。自定义标题的写法与 Obsidian 相同；GitHub 网页不支持，会显示成普通引用块。

运行 `mdpress migrate` 会自动转换 GitBook 的 `{% hint %}` 块。其中 `info` 对应 NOTE，`success` 对应 TIP，`warning` 对应 WARNING，`danger` 对应 CAUTION。

## 脚注

在正文中标出引用位置，在同一章补充注释。两处的标签要一致。

```markdown
这次调研覆盖了三个团队。[^survey]

归档资料也作了补充。[^archive]

[^survey]: 访谈于二月进行。
[^archive]: 资料来自三次发布记录。
    续行的内容向内缩进四个空格。
```

### 脚注功能

网站和单文件 HTML 会按章为脚注编号，并把注释放在该章末尾。读者可以点击正文中的编号查看注释，再跳回原处。

### 复杂的脚注内容

脚注可以包含 Markdown 格式：

```markdown
排序步骤见脚注[^algo]。

[^algo]: **快速排序**的步骤如下。

    1. 选定基准值。
    2. 按基准值将数组分区。
    3. 递归排序各分区。
```

## 自定义标题 ID

给可能改名的小节指定固定 ID，可以保留读者收藏的链接。下面的标题即使改名，只要保留 `{#setup}`，原链接就仍然有效。

```markdown
## 安装工具 {#setup}

下载适合自己操作系统的命令行工具。

[返回安装说明](#setup)
```

## 词汇表术语自动链接

mdPress 可以自动转换词汇表术语为链接。词汇表不是 `book.yaml` 中的配置项，而是与 `book.yaml` 同级的 `GLOSSARY.md` 文件，只要该文件存在，mdPress 就会自动识别：

```markdown
# 词汇表

## API

应用程序编程接口 - 用于构建软件应用程序的一组协议和工具。

## REST

表述性状态转移 - 用于设计网络应用程序的架构风格。

## JSON

JavaScript 对象表示法 - 一种轻量级数据交换格式。
```

每个二级标题是一个术语，其下方的文本是该术语的定义。构建时，mdPress 会：

- 追加一个自动生成的**词汇表**章节，列出所有术语；
- 把正文中出现的每个术语链接到对应条目，并把定义作为鼠标悬停提示。

匹配规则如下：

- **大小写。** 首字母之后还有大写字母、或全部为大写的术语（`API`、`IT`、`C`、`JavaScript`）被视为缩写或专有名词，只按原样匹配，因此术语 `IT` 不会链接单词 “it”。其他术语（`markdown`、`Markdown`、`container`）匹配全小写形式以及首字母大写形式（如句首），但不匹配 `MARKDOWN` 等其他写法。
- **完整单词。** 匹配两侧的字符不能是字母、数字或下划线（`API` 不会匹配 `APIs` 或 `API_KEY` 的一部分）。边界判断支持 Unicode，术语可以包含标点：`C++`、`C#` 和 `.NET` 都能被链接，但 `ASP.NET` 中不会找到 `.NET`。CJK 文本没有空格，因此 CJK 字符本身就算边界：`调用API时` 中的 `API` 和 `机器学习系统` 中的 `机器学习` 都会被链接。
- **优先匹配较长的术语。** 如果同时定义了 `REST API` 和 `API`，正文中的 `REST API` 会链接到完整术语的条目。
- **跳过的区域。** 代码、标题、公式、脚本以及你自己写的链接中的术语不会被链接。

每个条目的锚点是 `glossary-` 加上术语的 slug。slug 相同的术语（`C`、`C#` 和 `C++` 都化为 `c`）按名称字母顺序依次加上 `-2`、`-3` 等后缀。

### 手工编写词汇表章节

如果你希望词汇表页面包含额外说明、示例或自定义顺序，而不使用自动生成的列表，可以把它写成普通章节，并为每个术语指定自定义标题 ID，这样即使以后改写标题，指向它的链接依然有效：

```markdown
# 词汇表

## API {#api}

应用程序编程接口 - 用于构建软件应用程序的一组协议和工具。

## REST {#rest}

表述性状态转移 - 用于设计网络应用程序的架构风格。
```

## 交叉引用

使用相对路径和片段标识符在文档之间链接：

```markdown
[查看安装指南](./installation.md)
[查阅 API 参考](./api-reference.md#authentication)
[跳转到高级选项](#advanced-options)
```

### 交叉引用最佳实践

- 相对路径从当前章节所在的文件夹算起。`setup.md` 和 `./setup.md` 都指向同一文件夹中的文件。
- 要引用另一章中的某一节，用 `文件名.md#标题ID`。发布前运行 `mdpress validate` 可以查出目标文件或锚点缺失的问题。

### 引用小节编号

需要显示小节编号时，可给标题指定 ID，再用 `{{ref:ID}}` 引用。下面的例子在网页版中会生成带编号的链接，编号取决于这一节在书中的位置。

```markdown
## 安装工具 {#install-tools}

下载适合自己操作系统的工具。

安装步骤见 {{ref:install-tools}}。
```

### 图表编号

给图片或表格指定 ID，即可自动编号，并用 `{{ref:ID}}` 引用。ID 写在独占一段的图片后面，或写在表格下面紧挨着的一行：

```markdown
![构建流程](images/pipeline.png){#fig-pipeline}

| 格式 | 渲染引擎 |
|------|----------|
| PDF  | Chromium |
| ePub | 无       |
{#tab-engines}

如 {{ref:fig-pipeline}} 所示，各格式的渲染引擎见 {{ref:tab-engines}}。
```

图片会成为带图题的插图，图题为“图1: 构建流程”，取自图片的替代文字；表格上方加上表题“表1”。图和表在全书范围内连续编号，标签随书的语言变化（英文书为“Figure 1”“Table 1”），引用处显示同样的标签。网站、HTML、PDF、ePub 和 Typst PDF 中的编号与图题一致。

## 高级功能

### 组合功能

你可以在复杂文档中组合多个扩展：

````markdown
## 算法分析 {#algorithm-analysis}

时间复杂度是 $O(n \log n)$。请查看下方的流程图[^1]：

```mermaid
flowchart LR
    A[输入] --> B[排序]
    B --> C[输出]
```

[^1]: 此图表使用合并排序方法。
````

### 转义特殊字符

要原样显示美元符号或反引号，可以在符号前加上反斜杠。

```markdown
纸质版售价为 \$50。

字符 \` 用来标记行内代码的起点。
```

## 故障排除

### 公式没有排版

先确认公式两端的 `$` 没有被反斜杠转义，再用下面的简单表达式检查。

```markdown
测试：$x + y = z$
```

### 图表未显示

- 确认代码块的语言标记是 `mermaid` 或 `plantuml`。
- 运行 `mdpress doctor` 检查构建环境。先用一张简单的图测试，再根据构建提示中指明的章节和图表修改源码。

### 脚注问题

- 确保脚注标签在引用和定义之间匹配
- 将脚注定义与引用写在同一章节文件中
- 保持标签名称简洁且有意义

### 自定义 ID 冲突

- ID 在文档内必须唯一
- 避免在自定义 ID 中使用空格和特殊字符
- 仅使用小写字母、数字和连字符
