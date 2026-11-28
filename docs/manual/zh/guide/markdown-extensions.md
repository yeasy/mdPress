# 扩展 Markdown 功能

mdPress 通过强大的功能扩展标准 Markdown，包括数学方程、图表、脚注和自动链接。本指南涵盖 mdPress 中可用的高级 Markdown 功能。

## KaTeX 数学表达式

使用 KaTeX 语法编写数学方程。支持内联和展示模式。

公式如何抵达读者取决于格式。PDF 在构建时排版完成；ePub 和便携 HTML 也一样 —— mdPress 在构建期运行 KaTeX，交付的是排好的公式，因此既不需要联网，也不需要阅读器支持脚本（这对电子阅读器尤其重要，它们大多不执行 JavaScript）。多页站点也一样：随站点一起发布 KaTeX 样式表以及公式实际用到的字体，因此发布后的站点同样不依赖 CDN 来显示公式。不含公式的书不会附带任何相关资源。

### 内联数学

使用单个美元符号编写内联数学表达式：

```markdown
二次公式是 $ax^2 + bx + c = 0$。

爱因斯坦著名的方程是 $E = mc^2$。

前 $n$ 个自然数的和是 $\frac{n(n+1)}{2}$。
```

### 展示数学

使用双美元符号显示在自己的行上渲染的方程：

```markdown
勾股定理：

$$a^2 + b^2 = c^2$$

圆的公式：

$$A = \pi r^2$$
```

### 复杂方程

mdPress 支持所有标准 KaTeX 函数和符号：

```markdown
$$\int_0^\infty e^{-x^2} dx = \frac{\sqrt{\pi}}{2}$$

$$\frac{\partial f}{\partial x} = \lim_{h \to 0} \frac{f(x+h) - f(x)}{h}$$

$$\begin{pmatrix} a & b \\ c & d \end{pmatrix} \begin{pmatrix} x \\ y \end{pmatrix} = \begin{pmatrix} ax + by \\ cx + dy \end{pmatrix}$$
```

### 数学最佳实践

- 为重要方程使用展示模式 (`$$`)
- 为文本内的简短表达式使用内联模式 (`$`)
- 在复杂方程前添加解释文本
- 在实时预览中测试渲染以确保正确输出

## Mermaid 图表

使用 Mermaid 语法创建流程图、序列图、状态图等。

### 流程图

可视化流程和决策树：

```markdown
​```mermaid
flowchart TD
    A[开始] --> B{决策}
    B -->|是| C[流程 A]
    B -->|否| D[流程 B]
    C --> E[结束]
    D --> E
​```
```

### 序列图

显示系统或参与者之间的交互：

```markdown
​```mermaid
sequenceDiagram
    actor 用户
    用户->>浏览器: 点击按钮
    浏览器->>服务器: 发送请求
    服务器->>数据库: 查询数据
    数据库-->>服务器: 返回结果
    服务器-->>浏览器: 发送响应
    浏览器-->>用户: 显示结果
​```
```

### 状态图

文档化状态机和工作流：

```markdown
​```mermaid
stateDiagram-v2
    [*] --> 空闲
    空闲 --> 加载: 用户点击
    加载 --> 准备: 数据已加载
    准备 --> 处理: 点击开始按钮
    处理 --> 完成: 完成
    完成 --> [*]
​```
```

### 类图

模型化面向对象的系统：

```markdown
​```mermaid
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
​```
```

### 甘特图

使用时间线可视化进行项目规划：

```markdown
​```mermaid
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
​```
```

### 饼图

显示数据分布：

```markdown
​```mermaid
pie title 浏览器市场份额
    "Chrome" : 65
    "Firefox" : 15
    "Safari" : 15
    "其他" : 5
​```
```

### 图表如何绘制

与 PlantUML 一样，mdPress 在构建时把 Mermaid 图表绘制成 SVG 并嵌入输出：PDF、
便携 HTML、站点、ePub 和 Typst PDF 中都是绘制好的图。显示图表不再从 CDN 加载任何
内容，PDF 打印前也不必等待脚本；ePub 阅读器虽然不运行 JavaScript，也能显示图表。

绘制在无头 Chrome（即打印 PDF 所用的浏览器）中进行，使用 mdPress 内置的 Mermaid
（11.16.0，与客户端回退方案加载的是同一个文件），并且屏蔽了网络。Mermaid 以 `strict`
安全级别运行、标签绘制为 SVG 文本，每张图在嵌入前都会经过清理。输出可复现：同样的
源码每次构建都得到同样的 SVG。绘制结果缓存在 mdPress 缓存目录（`mermaid/`）中，未改动
的图在下次构建或 `mdpress serve` 刷新时不再重画。

构建时绘制的图表类型：流程图（`graph`）、序列图、类图、状态图、实体关系图、甘特图、
饼图、git 图、思维导图、时间线、象限图、XY 图、桑基图、块图、看板、架构图、数据包图、
需求图、C4 和雷达图。深色模式下，图表放在白色卡片上，保持绘制时的配色。

以下情况仍由读者的浏览器绘制（与以前一样，从 jsDelivr CDN 加载锁定版本并做完整性
校验的 Mermaid），ePub 中则显示图表源码：

- **没有 Chrome。** 未安装 Chrome/Chromium 或无法启动时，构建时不绘制任何图表，构建会
  提示一次。安装 Chrome（或设置 `MDPRESS_CHROME_PATH`）即可嵌入。
- **Mermaid 拒绝的图表。** 构建会给出警告，指明章节、第几张图以及 Mermaid 的报错，例如
  `diagram 3 (flowchart): Parse error on line 2: … Expecting 'AMP', … got 'PS'`。
  `mdpress validate` 会报告同样的错误。
- **用户旅程图（journey）。** Mermaid 把它的标签绘制为 HTML，无法安全地内联，因此
  仍由浏览器绘制。

## PlantUML 图表

mdPress 在构建时把 ```plantuml 代码块渲染成 SVG，图直接成为输出的一部分 ——
PDF、便携 HTML、站点、ePub 和 Typst PDF 中都一样 —— 读者的浏览器无需运行任何 JavaScript。

```markdown
​```plantuml
Alice -> Bob: 请求
Bob --> Alice: 响应
​```
```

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

mdPress 会把 GitHub 风格的提示引用块渲染成带样式的提示框,在所有输出格式中生效
—— 站点、便携 HTML、PDF 和 ePub:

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

每种类型有各自的图标、标签和强调色。标记可以与第一段同段(`> [!NOTE]` 直接跟
`> 正文`),也可以独占一行、正文放在后续引用段落里。没有标记的引用块仍是普通
引用块。

`mdpress migrate` 会自动把 GitBook 的 `{% hint %}` 块转换成这些提示框
(`info` → NOTE,`success` → TIP,`warning` → WARNING,`danger` → CAUTION)。

## 脚注

添加脚注以提供额外上下文，而不中断主要文本：

```markdown
这是带脚注的一些文本[^1]。

带有不同脚注的另一句话[^2]。

[^1]: 这是第一个脚注的内容。
[^2]: 这是第二个脚注。如果缩进
    连续行，它可以跨越多行。
```

### 脚注功能

- 脚注自动编号
- 读者可以点击脚注引用跳转到脚注
- 脚注出现在文档末尾
- 对于有许多脚注的复杂文档，使用有意义的标签

### 复杂的脚注内容

脚注可以包含 Markdown 格式：

```markdown
该算法[^algo] 是有据可查的。

[^algo]: **快速排序**算法：

    1. 选择一个枢轴
    2. 分区数组
    3. 递归排序分区
```

## 自定义标题 ID

虽然 mdPress 自动生成标题 ID，但你可以为特殊情况指定自定义 ID：

```markdown
# 我的标题 {#custom-id}

这里是一些内容。

[跳回](#custom-id)
```

自定义 ID 在以下情况下很有用：
- 你改变标题文本但想保持稳定链接
- 你需要特定 URL 结构
- 你正在从另一个文档系统迁移
- 你想要短的、易记的 ID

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
- **长者优先。** 较长的术语优先，因此 `REST API` 会作为一个术语链接，而不是拆成 `REST` 和 `API`。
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

- 使用以 `./` 或 `../` 开头的相对路径
- 链接到部分时包括片段标识符
- 在实时预览中测试链接以确保它们有效
- 避免在最终构建中链接损坏

### 程序化引用

在复杂文档中，你可能以编程方式引用部分：

```markdown
有关详情，请参见[第{{section-number}}部分](./reference.md)。
```

（注意：此示例显示该概念；实际实现取决于你的 mdPress 配置。）

## 高级功能

### 组合功能

你可以在复杂文档中组合多个扩展：

```markdown
## 算法分析 {#algorithm-analysis}

时间复杂度是 $O(n \log n)$。请查看下方的流程图[^1]：

​```mermaid
flowchart LR
    A[输入] --> B[排序]
    B --> C[输出]
​```

[^1]: 此图表使用合并排序方法。
```

### 转义特殊字符

当你需要文字美元符号或其他特殊字符时：

```markdown
价格是 \$50，不是 $50 作为公式。

转义反引号：\`文字反引号\`
```

## 故障排除

### 数学未呈现

确保美元符号未转义且 KaTeX 表达式有效。先测试简单表达式：

```markdown
测试：$x + y = z$
```

### 图表未显示

- 验证代码块语言标识符是 `mermaid` 或 `plantuml`
- 对于 PlantUML，运行 `mdpress doctor` 查看会由哪个渲染器（如果有）来绘制
- 根据官方文档检查语法
- 先用更简单的图表测试
- 检查浏览器控制台的错误消息

### 脚注问题

- 确保脚注标签在引用和定义之间匹配
- 脚注定义可以在引用后的任何地方
- 保持标签名称简洁且有意义

### 自定义 ID 冲突

- ID 在文档内必须唯一
- 避免在自定义 ID 中使用空格和特殊字符
- 仅使用小写字母、数字和连字符
