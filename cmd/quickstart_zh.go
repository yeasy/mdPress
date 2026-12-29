package cmd

const chineseSampleExport = "- 在原生 Mac 版中，选「文件 → 导出整本样书为网页」。如果打开的是自己的书稿，选「文件 → 导出…」，选择「整本书」和「单文件网页」。\n" +
	"- 在本机浏览器的编辑预览里，选「更多 → 发布检查 → 下载单文件网页」。\n" +
	"- 在终端里，进入书稿目录，运行 `mdpress build --format html`。\n\n" +
	"用浏览器打开生成的 HTML，搜一下你在前言里写的那句话，再从目录跳到另一章。\n"

func chineseQuickstartBook(name string) quickstartBook {
	return quickstartBook{
		sample: true, language: "zh-CN", subtitle: "用 Markdown 写一本手册", author: "示例作者",
		description: "从写第一段正文，到添加章节、检查链接和分享成品。",
		readme: "# " + name + "\n\n在 Mac 版中打开这个文件夹，或在本目录运行 `mdpress serve --edit --open` 启动浏览器预览。改写前言中的一句话。停笔片刻，改动会自动保存到 `preface.md`。\n\n" +
			"## 导出整本书\n\n" + chineseSampleExport + "\n" +
			"## 添加章节\n\n在 `book.yaml` 同目录新建 `field-notes.md`，写下标题 `# 现场笔记` 和正文。" +
			"在浏览器里打开「更多 → 发布检查」，点击 **加入目录…**，选择位置并 **确认加入**。也可以手动把下面两行写入 `book.yaml` 的 `chapters` 列表。\n\n" +
			"```yaml\n  - title: \"现场笔记\"\n    file: field-notes.md\n```\n",
		imageGuide: "# 图片\n\n把书中用到的图片放在此目录。Markdown 中的图片路径从当前章节文件算起。\n",
		chapters: []quickstartChapter{
			{"preface.md", "前言", "# 前言\n\n这本手册写给谁？读完后，他们能做成什么？\n\n在浏览器的编辑预览或 Mac 应用中，点击这段话，写下给读者的介绍。改动默认会自动保存。\n\n写好后，按[检查与发布](chapter03/README.md)中的步骤，把整本书做成一个网页。\n"},
			{"chapter01/README.md", "开始写作", "# 开始写作\n\n用一句话说明本章要解决的问题，再用小节展开。\n\n## 第一个小节\n\n在这里写下具体做法和例子。\n"},
			{"chapter02/README.md", "组织章节", "# 组织章节\n\n在 `book.yaml` 的 `chapters` 列表中调整顺序。也可以在正文里链接到[开始写作](../chapter01/README.md)。\n"},
			{"chapter03/README.md", "检查与发布", "# 检查与发布\n\n导出前，先检查有没有遗漏的章节、缺图或失效的链接。选择你正在用的工具。\n\n" + chineseSampleExport},
		},
	}
}
