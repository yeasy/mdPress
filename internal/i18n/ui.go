package i18n

import "strings"

// UI is the interface wording of the web outputs — the multi-page site and
// the single-file HTML — in one language. It is the single source of truth
// for both: a label the two outputs share is one field, translated once.
//
// Every language carries every field; TestUITranslationsComplete fails on a
// gap, since a missing field would silently put English into an otherwise
// localized interface.
type UI struct {
	// Shared by the site and the single-file HTML.
	SkipToContent    string
	OnThisPage       string
	Properties       string // the desktop reader's front matter card
	Search           string
	SearchResultsOne string
	SearchResults    string // "%d" is the count
	MermaidFailed    string // shown above a diagram whose library could not be loaded

	// Site: page chrome.
	Previous       string
	Next           string
	EditPage       string
	PageOf         string // "%d" is the page, then the page count
	BuiltWith      string // "%s" is the generator
	HideSidebar    string
	LightMode      string
	WarmMode       string
	DarkMode       string
	SystemDefault  string
	Copy           string // code copy button
	Copied         string
	TwoPages       string // shows two facing pages
	TwoPagesHint   string // says once that two pages have room
	LineNumbers    string // numbers the lines of the text in the margin
	FocusReading   string // leaves the text alone on the screen
	FocusLeave     string
	FocusHint      string // says once how to reach the toolbar and leave, with a mouse
	FocusHintTouch string // the same for a touch screen
	TextSize       string // names the choice of text size
	TextSmaller    string
	TextLarger     string
	TextNormal     string // goes back to the book's own size
	Spacing        string // names the choice of space between lines
	SpacingTight   string
	SpacingNormal  string
	SpacingLoose   string
	Print          string // prints the page
	PrintFailed    string
	NotFoundTitle  string // 404 page
	NotFoundHome   string

	// Site: accessible names of controls and landmarks.
	NavToggle      string
	Breadcrumb     string
	PageNavigation string
	ToggleSection  string
	ThemeSwitcher  string
	MoreTools      string // the toolbar's menu of less used tools
	Language       string // names the menu that switches a book's language
	SectionLink    string // the permalink anchor beside a heading
	CodeRegion     string // a code block that scrolls sideways
	TableRegion    string // a table that scrolls sideways

	// Site: search.
	SearchPlaceholder string
	SearchKbd         string // keyboard shortcut hint
	NoResultsFor      string // followed by the quoted query
	SearchUnavailable string
	SearchPending     string // only chapter titles were searched so far
	RecentPages       string
	RecentEmpty       string
	SearchNavigate    string // keyboard legend
	SearchOpen        string
	SearchClose       string
	SearchMatchTitle  string // result badges
	SearchMatchPath   string
	SearchMatchText   string
	SearchApproximate string
	SearchMatched     string // "%s" is the query
	Shortcuts         string // title of the keyboard shortcut list
	KeyScroll         string // rows of that list, for the reading keys
	KeyHalfPage       string
	KeyTopBottom      string
	KeyTurnPage       string
	KeyMatches        string

	// Single-file HTML.
	ToggleTOC               string
	TableOfContents         string
	SearchTitle             string // tooltip; carries the keyboard shortcut
	SearchDialogPlaceholder string
	SearchCapped            string // appended when the result list is truncated
	NoResults               string
	NoResultsHint           string
	ToggleTheme             string
	ThemeLight              string // theme names for ThemeTitle
	ThemeWarm               string
	ThemeDark               string
	ThemeSystem             string
	ThemeTitle              string // "%s" is the current theme's name
	BookCover               string
	PrevChapter             string
	NextChapter             string
	ImagePreview            string
	BackToTop               string
	CopyCode                string
	ShowAllLines            string // "%d" is the number of lines in a code block
	ShowWholeDiagram        string
	ShowLess                string
}

// uiStrings holds the UI per primary language subtag. English is the fallback.
var uiStrings = map[string]UI{
	"en": { // English
		SkipToContent:           "Skip to content",
		OnThisPage:              "On this page",
		Properties:              "Properties",
		Search:                  "Search",
		Shortcuts:               "Keyboard shortcuts",
		KeyScroll:               "Scroll",
		KeyHalfPage:             "Half a page",
		KeyTopBottom:            "Top and bottom",
		KeyTurnPage:             "Turn the page",
		KeyMatches:              "Next and previous match",
		SearchResultsOne:        "1 result",
		SearchResults:           "%d results",
		MermaidFailed:           "Diagram not rendered: the Mermaid library could not be loaded (offline, or the CDN is blocked). Its source is shown below.",
		Previous:                "Previous",
		Next:                    "Next",
		EditPage:                "Edit this page",
		PageOf:                  "Page %d of %d",
		BuiltWith:               "Built with %s",
		HideSidebar:             "Hide sidebar",
		LightMode:               "Light mode",
		WarmMode:                "Soft green",
		DarkMode:                "Dark mode",
		SystemDefault:           "System default",
		Copy:                    "Copy",
		Copied:                  "Copied!",
		TwoPages:                "Two pages",
		TwoPagesHint:            "Room for two pages – try it",
		LineNumbers:             "Line numbers",
		FocusReading:            "Focus reading",
		FocusLeave:              "Leave focus reading",
		FocusHint:               "Move the pointer to the top for the toolbar. Press Esc to leave.",
		FocusHintTouch:          "Tap the page to show the toolbar.",
		TextSize:                "Text size",
		TextSmaller:             "Smaller text",
		TextLarger:              "Larger text",
		TextNormal:              "The book's own size",
		Spacing:                 "Line spacing",
		SpacingTight:            "Compact",
		SpacingNormal:           "Standard",
		SpacingLoose:            "Relaxed",
		Print:                   "Print this page",
		PrintFailed:             "Some images could not be loaded. Try printing again.",
		SearchPending:           "Searching the full text…",
		NotFoundTitle:           "Page not found",
		NotFoundHome:            "Back to home",
		NavToggle:               "Toggle navigation menu",
		Breadcrumb:              "Breadcrumb",
		PageNavigation:          "Page navigation",
		ToggleSection:           "Expand or collapse this section",
		SectionLink:             "Link to this section",
		CodeRegion:              "Code block",
		TableRegion:             "Table",
		ThemeSwitcher:           "Theme",
		MoreTools:               "More",
		Language:                "Language",
		SearchPlaceholder:       "Type to search…",
		SearchKbd:               "Ctrl/⌘ K",
		NoResultsFor:            "No results for",
		SearchUnavailable:       "Search unavailable",
		RecentPages:             "Recent pages",
		RecentEmpty:             "No recent pages yet",
		SearchNavigate:          "navigate",
		SearchOpen:              "open",
		SearchClose:             "close",
		SearchMatchTitle:        "title",
		SearchMatchPath:         "path",
		SearchMatchText:         "text",
		SearchApproximate:       "approximate",
		SearchMatched:           "Matched: %s",
		ToggleTOC:               "Toggle table of contents",
		TableOfContents:         "Table of contents",
		SearchTitle:             "Full-text search (⌘K / Ctrl+K)",
		SearchDialogPlaceholder: "Search documents... (press ESC to close)",
		SearchCapped:            " (showing first 50)",
		NoResults:               "No results found",
		NoResultsHint:           "Try different keywords or check the spelling",
		ToggleTheme:             "Toggle theme",
		ThemeLight:              "Light",
		ThemeWarm:               "Soft green",
		ThemeDark:               "Dark",
		ThemeSystem:             "System",
		ThemeTitle:              "Theme: %s (click to toggle)",
		BookCover:               "Book cover",
		PrevChapter:             "← Previous chapter",
		NextChapter:             "Next chapter →",
		ImagePreview:            "Image preview",
		BackToTop:               "Back to top",
		CopyCode:                "Copy code",
		ShowAllLines:            "Show all %d lines",
		ShowWholeDiagram:        "Show the whole diagram",
		ShowLess:                "Show less",
	},
	"zh": { // Chinese (Simplified)
		SkipToContent:           "跳到正文",
		OnThisPage:              "本页目录",
		Properties:              "属性",
		Search:                  "搜索",
		Shortcuts:               "键盘快捷键",
		KeyScroll:               "滚动",
		KeyHalfPage:             "翻半屏",
		KeyTopBottom:            "页首与页尾",
		KeyTurnPage:             "翻页",
		KeyMatches:              "下一处、上一处匹配",
		SearchResultsOne:        "1 个结果",
		SearchResults:           "%d 个结果",
		MermaidFailed:           "图表未渲染：无法加载 Mermaid 库（可能处于离线状态或该 CDN 被拦截），以下为图表源码。",
		Previous:                "上一页",
		Next:                    "下一页",
		EditPage:                "编辑此页",
		PageOf:                  "第 %d 页，共 %d 页",
		BuiltWith:               "使用 %s 构建",
		HideSidebar:             "隐藏侧边栏",
		LightMode:               "浅色模式",
		WarmMode:                "护眼模式",
		DarkMode:                "深色模式",
		SystemDefault:           "跟随系统",
		Copy:                    "复制",
		Copied:                  "已复制！",
		TwoPages:                "双页阅读",
		TwoPagesHint:            "窗口够宽，试试双页阅读",
		LineNumbers:             "正文行号",
		FocusReading:            "专注阅读",
		FocusLeave:              "退出专注阅读",
		FocusHint:               "指针移到顶部可显示工具栏，按 Esc 退出",
		FocusHintTouch:          "轻点页面可显示工具栏",
		TextSize:                "字号",
		TextSmaller:             "缩小文字",
		TextLarger:              "放大文字",
		TextNormal:              "恢复原字号",
		Spacing:                 "行距",
		SpacingTight:            "紧凑",
		SpacingNormal:           "标准",
		SpacingLoose:            "宽松",
		Print:                   "打印本页",
		PrintFailed:             "有图片加载失败，请重试打印。",
		SearchPending:           "正在搜索全文…",
		NotFoundTitle:           "页面未找到",
		NotFoundHome:            "返回首页",
		NavToggle:               "切换导航菜单",
		Breadcrumb:              "面包屑导航",
		PageNavigation:          "翻页导航",
		ToggleSection:           "展开或折叠此章节",
		SectionLink:             "链接到本节",
		CodeRegion:              "代码块",
		TableRegion:             "表格",
		ThemeSwitcher:           "主题",
		MoreTools:               "更多",
		Language:                "语言",
		SearchPlaceholder:       "输入关键词搜索…",
		SearchKbd:               "Ctrl/⌘ K",
		NoResultsFor:            "未找到相关结果：",
		SearchUnavailable:       "搜索不可用",
		RecentPages:             "最近访问",
		RecentEmpty:             "还没有最近访问的页面",
		SearchNavigate:          "选择",
		SearchOpen:              "打开",
		SearchClose:             "关闭",
		SearchMatchTitle:        "标题",
		SearchMatchPath:         "路径",
		SearchMatchText:         "正文",
		SearchApproximate:       "近似",
		SearchMatched:           "已定位到：%s",
		ToggleTOC:               "切换目录",
		TableOfContents:         "目录",
		SearchTitle:             "全文搜索（⌘K / Ctrl+K）",
		SearchDialogPlaceholder: "搜索文档…（按 ESC 关闭）",
		SearchCapped:            "（仅显示前 50 个）",
		NoResults:               "未找到相关结果",
		NoResultsHint:           "请尝试其他关键词或检查拼写",
		ToggleTheme:             "切换主题",
		ThemeLight:              "浅色",
		ThemeWarm:               "护眼",
		ThemeDark:               "深色",
		ThemeSystem:             "跟随系统",
		ThemeTitle:              "主题：%s（点击切换）",
		BookCover:               "封面",
		PrevChapter:             "← 上一章",
		NextChapter:             "下一章 →",
		ImagePreview:            "图片预览",
		BackToTop:               "回到顶部",
		CopyCode:                "复制代码",
		ShowAllLines:            "展开全部 %d 行",
		ShowWholeDiagram:        "展开全图",
		ShowLess:                "收起",
	},
	"ja": { // Japanese
		SkipToContent:           "本文へスキップ",
		OnThisPage:              "このページの目次",
		Properties:              "プロパティ",
		Search:                  "検索",
		Shortcuts:               "キーボードショートカット",
		KeyScroll:               "スクロール",
		KeyHalfPage:             "半ページ移動",
		KeyTopBottom:            "先頭と末尾",
		KeyTurnPage:             "ページをめくる",
		KeyMatches:              "次の一致、前の一致",
		SearchResultsOne:        "1 件の結果",
		SearchResults:           "%d 件の結果",
		MermaidFailed:           "図は描画されていません：Mermaid ライブラリを読み込めませんでした（オフラインまたは CDN がブロックされています）。以下はソースです。",
		Previous:                "前へ",
		Next:                    "次へ",
		EditPage:                "このページを編集",
		PageOf:                  "%d / %d ページ",
		BuiltWith:               "%s で構築",
		HideSidebar:             "サイドバーを隠す",
		LightMode:               "ライトモード",
		WarmMode:                "やわらかい緑",
		DarkMode:                "ダークモード",
		SystemDefault:           "システムデフォルト",
		Copy:                    "コピー",
		Copied:                  "コピー済み！",
		TwoPages:                "見開き表示",
		TwoPagesHint:            "見開き表示で読めます",
		LineNumbers:             "行番号",
		FocusReading:            "集中モード",
		FocusLeave:              "集中モードを終了",
		FocusHint:               "ポインタを上端に移動するとツールバーが表示されます。Esc で終了します",
		FocusHintTouch:          "ページをタップするとツールバーが表示されます",
		TextSize:                "文字サイズ",
		TextSmaller:             "文字を小さく",
		TextLarger:              "文字を大きく",
		TextNormal:              "元のサイズに戻す",
		Spacing:                 "行間",
		SpacingTight:            "狭め",
		SpacingNormal:           "標準",
		SpacingLoose:            "広め",
		Print:                   "このページを印刷",
		PrintFailed:             "読み込めない画像があります。もう一度印刷してください。",
		SearchPending:           "全文を検索中…",
		NotFoundTitle:           "ページが見つかりません",
		NotFoundHome:            "ホームに戻る",
		NavToggle:               "ナビゲーションメニューを切り替え",
		Breadcrumb:              "パンくずリスト",
		PageNavigation:          "ページナビゲーション",
		ToggleSection:           "このセクションを展開/折りたたむ",
		SectionLink:             "このセクションへのリンク",
		CodeRegion:              "コードブロック",
		TableRegion:             "表",
		ThemeSwitcher:           "テーマ",
		MoreTools:               "その他",
		Language:                "言語",
		SearchPlaceholder:       "検索…",
		SearchKbd:               "Ctrl/⌘ K",
		NoResultsFor:            "結果なし：",
		SearchUnavailable:       "検索利用不可",
		RecentPages:             "最近のページ",
		RecentEmpty:             "最近開いたページはまだありません",
		SearchNavigate:          "移動",
		SearchOpen:              "開く",
		SearchClose:             "閉じる",
		SearchMatchTitle:        "タイトル",
		SearchMatchPath:         "パス",
		SearchMatchText:         "本文",
		SearchApproximate:       "近似一致",
		SearchMatched:           "一致箇所：%s",
		ToggleTOC:               "目次の表示切り替え",
		TableOfContents:         "目次",
		SearchTitle:             "全文検索（⌘K / Ctrl+K）",
		SearchDialogPlaceholder: "ドキュメントを検索…（ESC で閉じる）",
		SearchCapped:            "（最初の 50 件を表示）",
		NoResults:               "結果が見つかりません",
		NoResultsHint:           "別のキーワードを試すか、綴りを確認してください",
		ToggleTheme:             "テーマ切り替え",
		ThemeLight:              "ライト",
		ThemeWarm:               "淡い緑",
		ThemeDark:               "ダーク",
		ThemeSystem:             "システム",
		ThemeTitle:              "テーマ：%s（クリックで切り替え）",
		BookCover:               "表紙",
		PrevChapter:             "← 前の章",
		NextChapter:             "次の章 →",
		ImagePreview:            "画像プレビュー",
		BackToTop:               "トップへ戻る",
		CopyCode:                "コードをコピー",
		ShowAllLines:            "全 %d 行を表示",
		ShowWholeDiagram:        "図全体を表示",
		ShowLess:                "折りたたむ",
	},
	"ko": { // Korean
		SkipToContent:           "본문으로 건너뛰기",
		OnThisPage:              "이 페이지 목차",
		Properties:              "속성",
		Search:                  "검색",
		Shortcuts:               "키보드 단축키",
		KeyScroll:               "스크롤",
		KeyHalfPage:             "반 페이지 이동",
		KeyTopBottom:            "맨 위와 맨 아래",
		KeyTurnPage:             "쪽 넘기기",
		KeyMatches:              "다음 일치, 이전 일치",
		SearchResultsOne:        "결과 1개",
		SearchResults:           "결과 %d개",
		MermaidFailed:           "다이어그램이 렌더링되지 않았습니다. Mermaid 라이브러리를 불러올 수 없습니다(오프라인이거나 CDN이 차단됨). 아래는 소스입니다.",
		Previous:                "이전",
		Next:                    "다음",
		EditPage:                "이 페이지 편집",
		PageOf:                  "%d / %d 페이지",
		BuiltWith:               "%s(으)로 제작",
		HideSidebar:             "사이드바 숨기기",
		LightMode:               "라이트 모드",
		WarmMode:                "부드러운 녹색",
		DarkMode:                "다크 모드",
		SystemDefault:           "시스템 기본값",
		Copy:                    "복사",
		Copied:                  "복사됨!",
		TwoPages:                "두 쪽 보기",
		TwoPagesHint:            "두 쪽 보기로 읽어 보세요",
		LineNumbers:             "줄 번호",
		FocusReading:            "집중해서 읽기",
		FocusLeave:              "집중해서 읽기 끝내기",
		FocusHint:               "포인터를 맨 위로 옮기면 도구 막대가 나타납니다. Esc를 누르면 끝납니다",
		FocusHintTouch:          "페이지를 탭하면 도구 막대가 나타납니다",
		TextSize:                "글자 크기",
		TextSmaller:             "글자 작게",
		TextLarger:              "글자 크게",
		TextNormal:              "원래 크기로",
		Spacing:                 "줄 간격",
		SpacingTight:            "좁게",
		SpacingNormal:           "보통",
		SpacingLoose:            "넓게",
		Print:                   "이 페이지 인쇄",
		PrintFailed:             "불러오지 못한 이미지가 있습니다. 다시 인쇄해 주세요.",
		SearchPending:           "전체 본문 검색 중…",
		NotFoundTitle:           "페이지를 찾을 수 없습니다",
		NotFoundHome:            "홈으로 돌아가기",
		NavToggle:               "탐색 메뉴 전환",
		Breadcrumb:              "탐색 경로",
		PageNavigation:          "페이지 탐색",
		ToggleSection:           "이 섹션 펼치기/접기",
		SectionLink:             "이 섹션으로 연결되는 링크",
		CodeRegion:              "코드 블록",
		TableRegion:             "표",
		ThemeSwitcher:           "테마",
		MoreTools:               "더 보기",
		Language:                "언어",
		SearchPlaceholder:       "검색어 입력…",
		SearchKbd:               "Ctrl/⌘ K",
		NoResultsFor:            "검색 결과 없음:",
		SearchUnavailable:       "검색을 사용할 수 없음",
		RecentPages:             "최근 페이지",
		RecentEmpty:             "최근 방문한 페이지가 없습니다",
		SearchNavigate:          "이동",
		SearchOpen:              "열기",
		SearchClose:             "닫기",
		SearchMatchTitle:        "제목",
		SearchMatchPath:         "경로",
		SearchMatchText:         "본문",
		SearchApproximate:       "유사 검색",
		SearchMatched:           "일치: %s",
		ToggleTOC:               "목차 전환",
		TableOfContents:         "목차",
		SearchTitle:             "전체 텍스트 검색 (⌘K / Ctrl+K)",
		SearchDialogPlaceholder: "문서 검색… (ESC로 닫기)",
		SearchCapped:            " (처음 50개 표시)",
		NoResults:               "결과가 없습니다",
		NoResultsHint:           "다른 키워드를 사용하거나 철자를 확인하세요",
		ToggleTheme:             "테마 전환",
		ThemeLight:              "라이트",
		ThemeWarm:               "연한 녹색",
		ThemeDark:               "다크",
		ThemeSystem:             "시스템",
		ThemeTitle:              "테마: %s (클릭하여 전환)",
		BookCover:               "표지",
		PrevChapter:             "← 이전 장",
		NextChapter:             "다음 장 →",
		ImagePreview:            "이미지 미리보기",
		BackToTop:               "맨 위로",
		CopyCode:                "코드 복사",
		ShowAllLines:            "전체 %d줄 보기",
		ShowWholeDiagram:        "전체 그림 보기",
		ShowLess:                "접기",
	},
	"fr": { // French
		SkipToContent:           "Aller au contenu",
		OnThisPage:              "Sur cette page",
		Properties:              "Propriétés",
		Search:                  "Rechercher",
		Shortcuts:               "Raccourcis clavier",
		KeyScroll:               "Défiler",
		KeyHalfPage:             "Demi-page",
		KeyTopBottom:            "Début et fin",
		KeyTurnPage:             "Tourner la page",
		KeyMatches:              "Occurrence suivante, précédente",
		SearchResultsOne:        "1 résultat",
		SearchResults:           "%d résultats",
		MermaidFailed:           "Diagramme non rendu : la bibliothèque Mermaid n'a pas pu être chargée (hors ligne, ou CDN bloqué). Sa source est affichée ci-dessous.",
		Previous:                "Précédent",
		Next:                    "Suivant",
		EditPage:                "Modifier cette page",
		PageOf:                  "Page %d sur %d",
		BuiltWith:               "Créé avec %s",
		HideSidebar:             "Masquer la barre latérale",
		LightMode:               "Mode clair",
		WarmMode:                "Vert doux",
		DarkMode:                "Mode sombre",
		SystemDefault:           "Réglage système",
		Copy:                    "Copier",
		Copied:                  "Copié !",
		TwoPages:                "Deux pages",
		TwoPagesHint:            "Essayez la lecture sur deux pages",
		LineNumbers:             "Numéros de ligne",
		FocusReading:            "Lecture concentrée",
		FocusLeave:              "Quitter la lecture concentrée",
		FocusHint:               "Placez la souris en haut pour afficher la barre d’outils. Échap pour quitter.",
		FocusHintTouch:          "Touchez la page pour afficher la barre d’outils.",
		TextSize:                "Taille du texte",
		TextSmaller:             "Texte plus petit",
		TextLarger:              "Texte plus grand",
		TextNormal:              "Taille d’origine",
		Spacing:                 "Interligne",
		SpacingTight:            "Serré",
		SpacingNormal:           "Normal",
		SpacingLoose:            "Aéré",
		Print:                   "Imprimer cette page",
		PrintFailed:             "Certaines images n’ont pas pu être chargées. Réessayez l’impression.",
		SearchPending:           "Recherche dans tout le texte…",
		NotFoundTitle:           "Page introuvable",
		NotFoundHome:            "Retour à l'accueil",
		NavToggle:               "Basculer le menu de navigation",
		Breadcrumb:              "Fil d'Ariane",
		PageNavigation:          "Navigation entre pages",
		ToggleSection:           "Développer ou réduire cette section",
		SectionLink:             "Lien vers cette section",
		CodeRegion:              "Bloc de code",
		TableRegion:             "Tableau",
		ThemeSwitcher:           "Thème",
		MoreTools:               "Plus",
		Language:                "Langue",
		SearchPlaceholder:       "Rechercher…",
		SearchKbd:               "Ctrl/⌘ K",
		NoResultsFor:            "Aucun résultat pour",
		SearchUnavailable:       "Recherche indisponible",
		RecentPages:             "Pages récentes",
		RecentEmpty:             "Aucune page récente pour l'instant",
		SearchNavigate:          "naviguer",
		SearchOpen:              "ouvrir",
		SearchClose:             "fermer",
		SearchMatchTitle:        "titre",
		SearchMatchPath:         "chemin",
		SearchMatchText:         "texte",
		SearchApproximate:       "proche",
		SearchMatched:           "Correspondance : %s",
		ToggleTOC:               "Afficher ou masquer la table des matières",
		TableOfContents:         "Table des matières",
		SearchTitle:             "Recherche plein texte (⌘K / Ctrl+K)",
		SearchDialogPlaceholder: "Rechercher dans le document… (Échap pour fermer)",
		SearchCapped:            " (50 premiers affichés)",
		NoResults:               "Aucun résultat",
		NoResultsHint:           "Essayez d'autres mots-clés ou vérifiez l'orthographe",
		ToggleTheme:             "Changer de thème",
		ThemeLight:              "Clair",
		ThemeWarm:               "Vert doux",
		ThemeDark:               "Sombre",
		ThemeSystem:             "Système",
		ThemeTitle:              "Thème : %s (cliquer pour changer)",
		BookCover:               "Couverture",
		PrevChapter:             "← Chapitre précédent",
		NextChapter:             "Chapitre suivant →",
		ImagePreview:            "Aperçu de l'image",
		BackToTop:               "Retour en haut",
		CopyCode:                "Copier le code",
		ShowAllLines:            "Afficher les %d lignes",
		ShowWholeDiagram:        "Afficher tout le schéma",
		ShowLess:                "Réduire",
	},
}

// UIFor returns the interface wording for a book language such as "zh-CN",
// matching on the primary subtag and falling back to English.
func UIFor(lang string) UI {
	if ui, ok := uiStrings[primarySubtag(lang)]; ok {
		return ui
	}
	return uiStrings["en"]
}

// HasUI reports whether the interface is translated for lang. English and an
// empty language count as covered.
func HasUI(lang string) bool {
	base := primarySubtag(lang)
	if base == "" {
		return true
	}
	_, ok := uiStrings[base]
	return ok
}

// primarySubtag reduces a language tag such as "zh-Hans" or "pt_BR" to its
// lowercased primary subtag ("zh", "pt").
func primarySubtag(lang string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(lang)), "-")
	base, _, _ = strings.Cut(base, "_")
	return base
}
