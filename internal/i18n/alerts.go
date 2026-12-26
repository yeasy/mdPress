package i18n

// alertLabels titles the GitHub-style alerts ("> [!NOTE]") that have no title
// of their own, per primary language subtag and alert type.
var alertLabels = map[string]map[string]string{
	"en": {"NOTE": "Note", "TIP": "Tip", "IMPORTANT": "Important", "WARNING": "Warning", "CAUTION": "Caution"},
	"zh": {"NOTE": "说明", "TIP": "提示", "IMPORTANT": "重要", "WARNING": "警告", "CAUTION": "当心"},
	"ja": {"NOTE": "補足", "TIP": "ヒント", "IMPORTANT": "重要", "WARNING": "警告", "CAUTION": "注意"},
	"ko": {"NOTE": "참고", "TIP": "팁", "IMPORTANT": "중요", "WARNING": "경고", "CAUTION": "주의"},
	"fr": {"NOTE": "Note", "TIP": "Conseil", "IMPORTANT": "Important", "WARNING": "Avertissement", "CAUTION": "Attention"},
}

// AlertLabel returns the title of an alert of the given type ("NOTE") in a book
// language such as "zh-CN", falling back to English.
func AlertLabel(lang, kind string) string {
	if labels, ok := alertLabels[primarySubtag(lang)]; ok {
		return labels[kind]
	}
	return alertLabels["en"][kind]
}
