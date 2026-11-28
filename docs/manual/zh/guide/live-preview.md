# 实时预览

`mdpress serve` 会构建站点预览、启动本地 HTTP 服务器，并在源文件变化时重新加载浏览器。它接受本地目录或 GitHub URL；不传入源时使用当前目录。

## 启动

```bash
mdpress serve
```

默认情况下，它监听 `127.0.0.1:9000`，将预览输出写入 `_book/`，并且不会自动打开浏览器。

## 常用标志

- `--open` 在启动后打开浏览器。
- `--host 0.0.0.0` 将服务器暴露到你的网络中。
- `--port 3000` 指定端口。若不设置，mdPress 从 `9000` 开始，使用第一个可用端口。
- `--output ./preview` 将生成的站点写入其他目录。
- `--summary SUMMARY.md` 强制从指定的 summary 文件确定章节顺序。
- `--subdir docs` 预览源（或当前目录）中某个子目录里的书籍。

示例：

```bash
mdpress serve --host 0.0.0.0 --port 3000 --open
```

预览 GitHub 仓库时，可以用 `--branch` 选择分支：

```bash
mdpress serve https://github.com/yeasy/agentic_ai_guide --branch main
```

## 什么会触发重建

- Markdown 源文件，包括 `SUMMARY.md`、`GLOSSARY.md` 和 `LANGS.md`
- `book.yaml` / `book.yml` 以及 GitBook 风格的 `book.json`
- 引用的资源，例如图像和样式
- 创建、重命名、移动或删除文件和章节目录

如果一次变更只涉及样式表，页面会原地替换 CSS；同一批变更中只要包含其他文件，就会整页重新加载。

## Host 检查

预览服务器只响应发往 `localhost`、`127.0.0.1` 或 `[::1]`（以及 `--host` 指定的地址）的请求，其他主机名的请求会以 `403 Forbidden` 拒绝。这可以防御 DNS 重绑定攻击：你访问的网页把它自己的域名解析到 `127.0.0.1`，借此读取你的预览内容或实时重载通道。

使用 `--host 0.0.0.0` 时，服务器还会接受启动时打印的局域网 IP 地址以及本机主机名（带或不带 `.local`）。请通过这些地址访问预览。如果要经由你自己控制的隧道或反向代理访问，用 `--allowed-host` 显式指定该主机名（可重复）：

```bash
mdpress serve --allowed-host preview.example.com
```

## 说明

- 预览的组装方式与 `mdpress build --format site` 完全一致，包括术语表页面。站点旁边的 `_book/standalone.html` 是将整本书打包为单个自包含页面的版本；它在每次重建后于后台写入，因此站点就绪后浏览器会立即刷新，该文件稍后生成。
- `serve` 是浏览器预览路径。如果需要最终的分页检查，请使用 `mdpress build --format pdf` 或 `mdpress build --format html`。
- 如果在没有 `book.yaml` 或 `SUMMARY.md` 的仓库根目录运行，mdPress 会回退到自动发现，可能会收录比你预期更多的 Markdown 文件。
