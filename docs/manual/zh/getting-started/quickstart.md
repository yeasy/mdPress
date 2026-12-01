# 快速开始

用以下命令创建一个示例项目：

```bash
mdpress quickstart my-book
cd my-book
mdpress serve
```

在浏览器中打开命令输出的网址，编辑 `preface.md` 即可看到预览更新。

生成的配置以项目名作为 PDF 文件名的基础名，可以立即编辑。

`mdpress quickstart` 默认在 `my-book` 目录创建项目。它会拒绝写入非空目录。

## 后续步骤

- 编辑 `book.yaml` 设置标题、作者、主题和输出选项。
- 新增章节时，创建 Markdown 文件，再把它加入 `book.yaml` 现有的 `chapters` 列表。项目生成的 `README.md` 中有可直接复制的示例。
- 按 Ctrl+C 停止预览，运行 `mdpress validate --strict` 检查是否有遗漏的章节，再用 `mdpress build --format html` 导出整本书。
