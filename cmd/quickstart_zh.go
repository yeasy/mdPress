package cmd

func chineseQuickstartBook(name string) quickstartBook {
	return quickstartBook{
		language: "zh-CN", subtitle: "用 Markdown 写一本手册", author: "示例作者",
		description: "从写第一段正文，到添加章节、检查链接和分享成品。",
		readme: "# " + name + "\n\n" + "在本目录运行 `mdpress serve --edit --open`，打开终端显示的网址。编辑 `preface.md` 并保存，预览会随之更新。\n\n" +
			"## 添加章节\n\n在 `book.yaml` 同目录新建 `field-notes.md`，写下标题 `# 现场笔记` 和正文。" +
			"打开 **发布检查**，点击 **加入目录…**，选择位置并 **确认加入**。也可以手动把下面两行写入 `book.yaml` 的 `chapters` 列表。\n\n" +
			"```yaml\n  - title: \"现场笔记\"\n    file: field-notes.md\n```\n\n" +
			"打开预览中的 **发布检查**。确认内容后，在另一个终端进入本目录运行 `mdpress build --format html`，即可导出整本书。\n",
		imageGuide: "# 图片\n\n把书中用到的图片放在此目录。Markdown 中的图片路径从当前章节文件算起。\n",
		chapters: []quickstartChapter{
			{"preface.md", "前言", "# 前言\n\n这本手册写给谁？试着把这段话换成你对读者的介绍。\n\n在 macOS 桌面应用中打开自己的书稿，选「编辑 Markdown」，保存后可预览，点「导出」即可分享全书。使用浏览器预览时，页面会自动更新。\n"},
			{"chapter01/README.md", "开始写作", "# 开始写作\n\n用一句话说明本章要解决的问题，再用小节展开。\n\n## 第一个小节\n\n在这里写下具体做法和例子。\n"},
			{"chapter02/README.md", "组织章节", "# 组织章节\n\n在 `book.yaml` 的 `chapters` 列表中调整顺序。也可以在正文里链接到[开始写作](../chapter01/README.md)。\n"},
			{"chapter03/README.md", "检查与发布", "# 检查与发布\n\n点击预览顶部的 **发布检查**，修正遗漏的章节或失效的链接。\n\n用 `mdpress build --format html` 导出单文件 HTML，把它发给读者。\n"},
		},
	}
}
