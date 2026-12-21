# 文件夹知识库

在一个文件夹里一起搜索 PDF、Markdown、TXT、DOCX、EPUB、HTML 和 RTF。无需移动文件、转换格式或手工打标签。

## macOS 桌面版

[原生 Mac 版](../getting-started/installation.md#macos-桌面版)在本机建立索引，用系统自带的文字识别读取扫描件。开启自动整理后，资料卡和概念页以 Markdown 保存在 `.mdpress/knowledge/`，可在 Windows、macOS 和 Linux 上用 `mdpress kb` 查询。

![mdPress 文件夹知识库本地优先工作流](../assets/kb-workflow-zh.png)

### 60 秒上手

1. **打开资料文件夹。** 按 ⌘O 选择文件夹，也可以从访达把文件夹拖到窗口里。
2. **启用段落搜索。** 在侧栏点「设置知识库…」，保留默认的「段落搜索」，点「启用知识库」。首次索引需要一些时间，扫描件会在本机识别文字。
3. **找到原文。** 点「查找段落」，输入记得的几个词，再点搜索结果查看上下文。

> **Git 仓库提示：** 如果这个文件夹本身是 Git 仓库，选择「自动整理」时，开启弹窗会提供一键勾选「将 `.mdpress/knowledge/` 加入 `.gitignore`」，按需决定是否随仓库提交知识库产物。

## 选择适合你的模式

每个文件夹都可以独立设置模式、AI 服务商（支持本地 Ollama）与每日 token 上限。随时可以在「知识库设置」（侧栏或知识首页右上角齿轮）中切换。

![文件夹知识库三档模式：段落搜索、问答、自动整理](../assets/kb-modes-zh.png)

| 模式 | 发送给 AI 的内容 | 获得的能力 | 适合场景 |
| --- | --- | --- | --- |
| **段落搜索** | 无（100% 离线） | 跨格式 SQLite FTS5 全文检索 + 扫描件 PDF 本机 Vision OCR | 高敏感资料、零成本快搜 |
| **问答** | 仅当前问题和命中的几段原文 | 以上全部 + 带精确页码引用的问答 + 问答「存为笔记」 | 日常查资料、按次付费 |
| **自动整理** | 在每日 token 预算内发送正文 | 以上全部 + `.mdpress/knowledge/` 资料卡、概念页、主题、分层图谱、健康体检与 Agent 入口 `_index.md` / `SKILL.md` | 长期研究库、Claude Code 协作 |

## 核对出处，保存问答

在知识库侧栏提问时：

- **先本机检索，再送模型。** mdPress 先在本机 SQLite FTS5 中召回段落；如果你的服务商支持 `/embeddings`，会自动叠加语义向量做 RRF 混合排序，不支持的服务商则无感降级为纯 BM25。
- **核对出处。** 点回答中的引用编号，如 `[1]`，查看对应的 PDF 页码或 Markdown 标题。模型可能误读原文，引用前请核对上下文。
- **没有找到答案时，换个关键词。** 检索结果只覆盖已索引并命中的片段，也可以直接打开原文件查找。
- **存为笔记但不污染编译。** 点「存为笔记」可把有价值的问答保存到 `<文件夹>/问答笔记/`，并附带跳回原资料的相对链接。笔记的 frontmatter 会标记 `source: ai-answer`——它仍然可以被搜到，但永远不会被重新编译进资料卡或概念页，避免 AI 自引自证。

## 知识首页与交互式分层图谱

打开「项目知识」就能在本机「搜原文」，无需启用自动整理。在最新 Mac 预览版中，直接输入关键词，按回车打开首条结果。新文件加入索引时，搜索结果会自动更新。

开启 **自动整理** 后，也可以浏览主题、资料图谱、最近资料与待处理事项：

- **主题** — 用确定性聚类将相关概念归成稳定的主题卡片，并在新主题形成时自动生成简洁标题。
- **图谱** — 基于分层投影（单层上限 150 节点）的交互式知识图谱，大目录也能流畅操作：
  - 从「全部主题」出发，双击任意主题可下钻查看其内部概念与来源文档，双击概念可聚焦它的直接邻域。
  - 语义连线清晰区分可信度来源（`EXTRACTED`、`INFERRED` 以及橙色虚线的 `AMBIGUOUS`），单击任意节点即可在底部检查器查看摘要、关联与直达原文的引用按钮。
- **最近吸收** — 按时间列出后台刚整理好的资料卡摘要与标签。
- **待处理** — 本机自动体检出的近似重复文件（64-bit SimHash）、孤立/过期资料、提取失败项，以及疑似矛盾清单。

### 可选：跨资料概念对账

在「知识库设置」中开启 **自动跨资料概念对账**（或在任意 ≥ 2 个来源的概念详情页手动点「概念对账」），mdPress 会用单次概念级批处理把多份资料的说法放在一起核对：

- **旧说法不删除，标为「已被取代」。** 当明确更晚日期的新资料推翻旧说法时，旧说法会继续保留并标注 `已被 X（日期）取代`。内置日期护栏会阻止无日期或更早的笔记静默覆盖已有结论。
- **冲突直接写进概念页，不替你裁决。** 真正的观点分歧会写入概念页的 `## Conflicts` 段落（列出双方来源、日期与原文链接），并同步汇总到「待处理」。
- **同名不同义自动拆开。** 当同一个词在不同资料里指代完全不同的概念（如机器学习的 *Transformer* 与电力系统的 *变压器*）时，系统会记录按来源绑定的拆分规则，后续归并永不反弹合并。
- **反哺应用内问答。** 已对账概念的要点、取代提示与冲突摘要会自动注入应用内问答上下文，让小模型也能准确回答跨资料与时效变更问题。

## 多台 Mac 共享与隐私护栏

mdPress 严格区分「本机缓存」与「可共享的知识产物」：

- **仅存本机（不同步）：** SQLite 全文索引、向量库、本机状态与每日 token 账本都放在 `~/Library/Application Support/`，绝不污染你的云盘或仓库。
- **开放共享（纯 Markdown）：** `.mdpress/knowledge/` 内的所有文件都是确定性生成的纯 Markdown，没有共享可变清单文件，在 iCloud Drive 或 Git 同步时不易产生冲突副本。
- **多机自动省钱省算力：** 多台 Mac 共享同一目录时，第二台 Mac 会自动沿用已有来源 ID，跳过内容指纹一致的资料卡，并直接复用其他 Mac 已同步的 PDF/OCR 提取文本（`text/<source_id>.md`）。
- **按设备记录纠错：** 隐藏概念、合并同义词或拆分同名概念会追加写入各自设备的 `overrides/<device_id>.jsonl`，随时可在「知识库设置」中一键撤销。
- **默认跳过敏感文件：** `.git`、`node_modules`、`.venv`、`.env*`、私钥（`*.pem`、`*.key`、`id_rsa`、`id_ed25519`）以及文件名含 `secret`/`password`/`credential` 的文件默认永不索引；还可在目录根目录放置 `.mdpressignore`（语法同 `.gitignore`）自定义排除。
- **省电优先：** 扫描件 PDF 的本机 Vision OCR 默认仅在接通电源时运行，电池或低电量模式下自动暂停。

## 在浏览器里查原文

以下命令适用于 Windows、macOS 和 Linux。若 `mdpress kb --help` 没有列出 `index`，可按[源码安装说明](../getting-started/installation.md#用-go-安装或构建开发者)把 `@latest` 换成 `@main`，安装开发版。

在资料文件夹中打开终端，运行下面的命令。索引完成后，浏览器会自动打开本地搜索页。输入几个词，就能看到匹配的段落和出处，PDF 还会标出原页码。

```sh
mdpress kb index --open
```

按 Ctrl+C 关闭搜索页服务。下次可以直接运行 `mdpress kb search . "关键词"`。增删或修改资料后，再运行一次 `mdpress kb index`。默认索引存放在系统缓存的 `mdpress/knowledge-index/` 下，包含提取的原文。可在资料文件夹根目录的 `.mdpressignore` 中排除文件。扫描件需要安装 Tesseract 和相应语言包。

搜索无需 AI。要用本地模型回答问题，先用 `ollama list` 查看已安装的模型，再把 `mdpress kb ask . "问题" --model NAME` 中的 `NAME` 换成模型名称。请根据所附引文核对回答。更多选项见[命令行参考](../reference/cli-commands.md#kb)。

## 配合 Claude Code 与 AI Agent 使用（`mdpress kb`）

`.mdpress/knowledge/` 自动生成两个零配置 Agent 入口文件：

- `_index.md` — 开头提供「Start Here」阅读路线，随后列出核心枢纽概念、跨主题桥接、主题目录、已标记冲突与待确认关系。
- `SKILL.md` — 包含标准的 `name` / `description` frontmatter、渐进式查阅指引与诚实拒答规范，Claude Code 打开文件夹即可直接发现。

在 macOS、Linux 或 Windows 终端中，你或 AI Agent 可以直接用跨平台命令行 `mdpress kb` 只读检索同步过来的知识库（无需 GUI，零原生依赖）：

```bash
# 查看知识库统计与高频标签
mdpress kb status ./research --json

# 检索资料卡与概念页（加 --full 可扩展搜索原文 Markdown 与提取文本）
mdpress kb search ./research "注意力机制" --limit 8 --json

# 查看某个概念页（含日期、要点、冲突与出处链接）
mdpress kb concept ./research "Self-Attention" --json

# 查找两个概念在知识图谱中的最短关联路径
mdpress kb path ./research "Transformer" "KV Cache" --json

# 按标签、类型或日期筛选资料卡
mdpress kb sources ./research --tag "系统设计" --since 2024-01-01 --json
```

完整参数见[命令参考](../reference/cli-commands.md#kb)。如果你想在自己的真实文件夹上评测不同模型或对账开关的效果，可直接使用仓库内置的 [`scripts/eval-kb.py`](https://github.com/yeasy/mdPress/blob/main/scripts/eval-kb.py)。
