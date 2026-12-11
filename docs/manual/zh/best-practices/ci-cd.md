# 自动构建与发布

持续集成（CI）可以在书稿每次提交修改时检查内容，合并后再发布新版网站。下面的例子假定书稿放在仓库根目录。先在这个目录运行 `mdpress validate --strict` 和 `mdpress build --format site`，确认书稿在本机可以通过检查并生成网站。

## GitHub Actions

把下面的工作流保存为 `.github/workflows/book.yml`。到仓库的 **Settings → Pages**，选择 **GitHub Actions** 作为发布来源。向指定分支推送或提交拉取请求时，工作流会生成 PDF 供审阅。向 `main` 推送时，还会发布网站。

示例使用 GitHub 托管的 Ubuntu 24.04 运行环境，其中已安装生成 PDF 所需的 Chrome。如果从其他分支发布，请同时修改触发分支和部署条件。

```yaml
name: Build and Deploy Book

on:
  push:
    branches:
      - main
      - develop
  pull_request:
    branches:
      - main

jobs:
  build:
    runs-on: ubuntu-24.04
    permissions:
      contents: read

    steps:
      - name: Checkout code
        uses: actions/checkout@v6

      - name: Setup Go
        uses: actions/setup-go@v6
        with:
          go-version: '~1.26.12'
          cache: false

      - name: Install mdPress
        run: go install github.com/yeasy/mdpress@latest

      - name: Validate config
        run: mdpress validate --strict

      - name: Build PDF
        run: mdpress build --format pdf --output output.pdf

      - name: Upload PDF artifact
        uses: actions/upload-artifact@v4
        with:
          name: book-pdf
          path: output.pdf
          if-no-files-found: error
          retention-days: 30

      - name: Build HTML site
        run: mdpress build --format site

      - name: Upload Pages artifact
        if: github.ref == 'refs/heads/main' && github.event_name == 'push'
        uses: actions/upload-pages-artifact@v4
        with:
          path: '_book/'

  deploy:
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'
    needs: build
    runs-on: ubuntu-24.04
    permissions:
      pages: write
      id-token: write
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    steps:
      - name: Deploy Pages
        id: deployment
        uses: actions/deploy-pages@v4
```

运行完成后，在仓库的 **Actions** 中打开这次工作流，从 **Artifacts** 下载 `book-pdf`。部署任务中可以找到网站地址。如果检查失败，打开构建任务，先看第一个失败的步骤。[GitHub Pages 工作流说明](https://docs.github.com/en/pages/getting-started-with-github-pages/using-custom-workflows-with-github-pages)

## GitLab CI

把下面的配置保存为 `.gitlab-ci.yml`。提交合并请求时，流水线会生成一个可供审阅的 HTML 文件。默认分支更新后，GitLab Pages 会发布 mdPress 生成的 `public/` 目录。生成这两种格式都可以使用没有安装浏览器的运行环境。

```yaml
default:
  image: golang:1.26.12
  before_script:
    - go install github.com/yeasy/mdpress@latest

preview:
  script:
    - mdpress validate --strict
    - mdpress build --format html --output preview.html
  artifacts:
    paths: [preview.html]
  rules:
    - if: '$CI_PIPELINE_SOURCE == "merge_request_event"'

publish-site:
  stage: deploy
  script:
    - mdpress validate --strict
    - mdpress build --format site --output public
  pages: true
  rules:
    - if: '$CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH'
```

要审阅书稿，从合并请求对应的流水线下载任务产物 `preview.html`。部署成功后，在 GitLab 的 **Deploy → Pages** 可以找到网站地址。[GitLab Pages 使用说明](https://docs.gitlab.com/user/project/pages/getting_started/pages_from_scratch/)

## 按项目调整

- **书稿在子目录。** 在书稿目录中运行命令，上传成品时使用相对于仓库根目录的路径。多语言书稿应逐个检查语言目录，再从包含 `LANGS.md` 的目录构建，连同语言选择页一起上传整个网站。
- **固定发布版本。** 将 `@latest` 换成已验证过的 mdPress 版本标签。GitHub Actions 也可以用完整的提交 SHA 固定版本。
- **增加其他成品。** 要提供电子书，可以加上 `mdpress build --format epub --output handbook.epub` 并上传该文件。要预先查看多种格式的保存位置，可运行 `mdpress build --format html,epub,site --plan`。发布网站时请上传完整的网站目录，保留导航、搜索索引和资源文件。
- **使用自己的运行环境。** 通过 Chromium 生成 PDF 时，需要安装 Chrome 或 Chromium，以及书稿中各语种所需的字体。运行 `mdpress doctor` 可查看检测结果。[环境检查](../troubleshooting/doctor.md) · [构建性能](performance.md)
