package renderer

import "strings"

// standaloneUI holds the interface labels of the single-file HTML. They used
// to be English whatever the book's language, so a Chinese book opened with
// "Search", "On this page" and "Next chapter →" around Chinese prose.
//
// The languages match the site's (internal/output/site_ui.go) and the wording
// follows it where the two share a control.
type standaloneUI struct {
	SkipToContent     string
	ToggleTOC         string
	TableOfContents   string
	Search            string
	SearchTitle       string // tooltip; carries the keyboard shortcut
	ToggleTheme       string
	ThemeLight        string
	ThemeDark         string
	ThemeSystem       string
	ThemeTitle        string // "%s" is the current theme's name
	BookCover         string
	PrevChapter       string
	NextChapter       string
	OnThisPage        string
	SearchPlaceholder string
	SearchResultsOne  string
	SearchResults     string // "%d" is the count
	SearchCapped      string // appended when the list is truncated
	NoResults         string
	NoResultsHint     string
	ImagePreview      string
	BackToTop         string
	CopyCode          string
	MermaidFailed     string
}

var standaloneUIStrings = map[string]standaloneUI{
	"en": {
		SkipToContent:     "Skip to content",
		ToggleTOC:         "Toggle table of contents",
		TableOfContents:   "Table of contents",
		Search:            "Search",
		SearchTitle:       "Full-text search (⌘K / Ctrl+K)",
		ToggleTheme:       "Toggle theme",
		ThemeLight:        "Light",
		ThemeDark:         "Dark",
		ThemeSystem:       "System",
		ThemeTitle:        "Theme: %s (click to toggle)",
		BookCover:         "Book cover",
		PrevChapter:       "← Previous chapter",
		NextChapter:       "Next chapter →",
		OnThisPage:        "On this page",
		SearchPlaceholder: "Search documents... (press ESC to close)",
		SearchResultsOne:  "1 result",
		SearchResults:     "%d results",
		SearchCapped:      " (showing first 50)",
		NoResults:         "No results found",
		NoResultsHint:     "Try different keywords or check the spelling",
		ImagePreview:      "Image preview",
		BackToTop:         "Back to top",
		CopyCode:          "Copy code",
		MermaidFailed:     "Diagram not rendered: the Mermaid library could not be loaded (offline, or the CDN is blocked). Its source is shown below.",
	},
	"zh": {
		SkipToContent:     "跳到正文",
		ToggleTOC:         "切换目录",
		TableOfContents:   "目录",
		Search:            "搜索",
		SearchTitle:       "全文搜索（⌘K / Ctrl+K）",
		ToggleTheme:       "切换主题",
		ThemeLight:        "浅色",
		ThemeDark:         "深色",
		ThemeSystem:       "跟随系统",
		ThemeTitle:        "主题：%s（点击切换）",
		BookCover:         "封面",
		PrevChapter:       "← 上一章",
		NextChapter:       "下一章 →",
		OnThisPage:        "本页目录",
		SearchPlaceholder: "搜索文档…（按 ESC 关闭）",
		SearchResultsOne:  "1 个结果",
		SearchResults:     "%d 个结果",
		SearchCapped:      "（仅显示前 50 个）",
		NoResults:         "未找到相关结果",
		NoResultsHint:     "请尝试其他关键词或检查拼写",
		ImagePreview:      "图片预览",
		BackToTop:         "回到顶部",
		CopyCode:          "复制代码",
		MermaidFailed:     "图表未渲染：无法加载 Mermaid 库（可能处于离线状态或该 CDN 被拦截），以下为图表源码。",
	},
	"ja": {
		SkipToContent:     "本文へスキップ",
		ToggleTOC:         "目次の表示切り替え",
		TableOfContents:   "目次",
		Search:            "検索",
		SearchTitle:       "全文検索（⌘K / Ctrl+K）",
		ToggleTheme:       "テーマ切り替え",
		ThemeLight:        "ライト",
		ThemeDark:         "ダーク",
		ThemeSystem:       "システム",
		ThemeTitle:        "テーマ：%s（クリックで切り替え）",
		BookCover:         "表紙",
		PrevChapter:       "← 前の章",
		NextChapter:       "次の章 →",
		OnThisPage:        "このページの目次",
		SearchPlaceholder: "ドキュメントを検索…（ESC で閉じる）",
		SearchResultsOne:  "1 件の結果",
		SearchResults:     "%d 件の結果",
		SearchCapped:      "（最初の 50 件を表示）",
		NoResults:         "結果が見つかりません",
		NoResultsHint:     "別のキーワードを試すか、綴りを確認してください",
		ImagePreview:      "画像プレビュー",
		BackToTop:         "トップへ戻る",
		CopyCode:          "コードをコピー",
		MermaidFailed:     "図が表示されません：Mermaid ライブラリを読み込めませんでした（オフライン、または CDN がブロックされています）。以下は図のソースです。",
	},
	"ko": {
		SkipToContent:     "본문으로 건너뛰기",
		ToggleTOC:         "목차 전환",
		TableOfContents:   "목차",
		Search:            "검색",
		SearchTitle:       "전체 텍스트 검색 (⌘K / Ctrl+K)",
		ToggleTheme:       "테마 전환",
		ThemeLight:        "라이트",
		ThemeDark:         "다크",
		ThemeSystem:       "시스템",
		ThemeTitle:        "테마: %s (클릭하여 전환)",
		BookCover:         "표지",
		PrevChapter:       "← 이전 장",
		NextChapter:       "다음 장 →",
		OnThisPage:        "이 페이지의 목차",
		SearchPlaceholder: "문서 검색… (ESC로 닫기)",
		SearchResultsOne:  "결과 1개",
		SearchResults:     "결과 %d개",
		SearchCapped:      " (처음 50개 표시)",
		NoResults:         "결과가 없습니다",
		NoResultsHint:     "다른 키워드를 사용하거나 철자를 확인하세요",
		ImagePreview:      "이미지 미리보기",
		BackToTop:         "맨 위로",
		CopyCode:          "코드 복사",
		MermaidFailed:     "다이어그램이 렌더링되지 않았습니다. Mermaid 라이브러리를 불러올 수 없습니다(오프라인이거나 CDN이 차단됨). 아래는 소스입니다.",
	},
	"fr": {
		SkipToContent:     "Aller au contenu",
		ToggleTOC:         "Afficher ou masquer la table des matières",
		TableOfContents:   "Table des matières",
		Search:            "Rechercher",
		SearchTitle:       "Recherche plein texte (⌘K / Ctrl+K)",
		ToggleTheme:       "Changer de thème",
		ThemeLight:        "Clair",
		ThemeDark:         "Sombre",
		ThemeSystem:       "Système",
		ThemeTitle:        "Thème : %s (cliquer pour changer)",
		BookCover:         "Couverture",
		PrevChapter:       "← Chapitre précédent",
		NextChapter:       "Chapitre suivant →",
		OnThisPage:        "Sur cette page",
		SearchPlaceholder: "Rechercher dans le document… (Échap pour fermer)",
		SearchResultsOne:  "1 résultat",
		SearchResults:     "%d résultats",
		SearchCapped:      " (50 premiers affichés)",
		NoResults:         "Aucun résultat",
		NoResultsHint:     "Essayez d'autres mots-clés ou vérifiez l'orthographe",
		ImagePreview:      "Aperçu de l'image",
		BackToTop:         "Retour en haut",
		CopyCode:          "Copier le code",
		MermaidFailed:     "Diagramme non rendu : la bibliothèque Mermaid n'a pas pu être chargée (hors ligne, ou CDN bloqué). Sa source est affichée ci-dessous.",
	},
}

// standaloneUIFor returns the labels for a book language such as "zh-CN",
// matching on the primary subtag and falling back to English.
func standaloneUIFor(lang string) standaloneUI {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(lang)), "-")
	base, _, _ = strings.Cut(base, "_")
	if ui, ok := standaloneUIStrings[base]; ok {
		return ui
	}
	return standaloneUIStrings["en"]
}
