# Getting Started

This chapter introduces the basic mdpress workflow.

## Install mdpress

Install the latest version:

```bash
go install github.com/yeasy/mdpress@latest
```

## Create a Project

Create a new project with the quickstart command:

```bash
mdpress quickstart my-awesome-book
cd my-awesome-book
```

## Write Content

Each chapter is backed by a Markdown file. You can use standard Markdown syntax:

### Text Formatting

- **Bold text** uses double asterisks
- *Italic text* uses single asterisks
- `Inline code` uses backticks

### Code Blocks

Code fences support syntax highlighting for many languages:

```go
package main

import "fmt"

func main() {
    fmt.Println("Hello, mdpress!")
}
```

```python
def hello():
    print("Hello, mdpress!")

if __name__ == "__main__":
    hello()
```

## Build Output

After writing content, run the build commands:

```bash
# Build PDF
mdpress build

# Build HTML
mdpress build --format html

# Build multiple formats
mdpress build --format pdf,html,epub
```
