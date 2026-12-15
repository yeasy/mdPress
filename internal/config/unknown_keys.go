// unknown_keys.go reports book.yaml keys that mdpress does not recognize.
//
// The loader is deliberately non-strict — an unknown key must not break a
// build that used to work, and forward compatibility matters for a config file
// people copy between versions. But silently discarding a key is the worst
// possible outcome for the user: they edit book.yaml, rebuild, see no change,
// and have nothing to debug with. So unknown keys are surfaced as warnings,
// with a suggestion when a known sibling is close enough to be the intent.
package config

import (
	"reflect"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// UnknownKey is a config key with no corresponding field.
type UnknownKey struct {
	// Path is the dotted location in the document, e.g. "style.them".
	Path string
	// Suggestion is the closest known sibling key, or "" if none is close.
	// A suggestion that names another level, such as "book.title" for a
	// top-level title, contains a dot.
	Suggestion string
	// Line is the key's 1-based line in the document.
	Line int
}

// Hint renders the "did you mean" text for a warning, or a generic note.
func (u UnknownKey) Hint() string {
	if u.Suggestion == "" {
		return "not a recognized mdpress setting"
	}
	return `did you mean "` + u.Suggestion + `"?`
}

// FindUnknownKeys parses data as a generic document and walks it against the
// BookConfig type, collecting keys with no matching field.
func FindUnknownKeys(data []byte) []UnknownKey {
	doc, err := parseYAMLDocument(data)
	if err != nil {
		return nil // a parse error is reported by the caller's own unmarshal
	}
	return findUnknownKeys(doc)
}

// findUnknownKeys is FindUnknownKeys for an already parsed document.
func findUnknownKeys(doc *yaml.Node) []UnknownKey {
	var found []UnknownKey
	walkUnknownKeys(doc, reflect.TypeOf(BookConfig{}), "", map[reflect.Type]bool{}, &found)
	return found
}

// walkUnknownKeys compares one mapping level against a struct type and
// recurses into nested mappings.
func walkUnknownKeys(node *yaml.Node, t reflect.Type, prefix string, seen map[reflect.Type]bool, out *[]UnknownKey) {
	// Self-referential types (ChapterDef.Sections) would recurse forever, and
	// re-checking the same shape adds nothing.
	if seen[t] {
		return
	}
	seen[t] = true
	defer delete(seen, t)

	known := yamlFields(t)
	forEachMappingKey(node, func(keyNode, value *yaml.Node) {
		key := keyNode.Value
		field, ok := known[key]
		if !ok {
			// An exact match one level down beats sibling edit-distance:
			// GitBook's book.json keeps title/author/language at the top
			// level, so those are the expected mistakes here — and the
			// nearest-sibling guess turned top-level `title` into the
			// actively misleading `did you mean "style"?`.
			suggestion := nestedKeyHome(key, known)
			if suggestion == "" {
				suggestion = closestKey(key, known)
			}
			*out = append(*out, UnknownKey{
				Path:       prefix + key,
				Suggestion: suggestion,
				Line:       keyNode.Line,
			})
			return
		}
		descend(value, field.Type, prefix+key+".", seen, out)
	})
}

// descend follows a value into nested mappings and sequences.
func descend(value *yaml.Node, ft reflect.Type, prefix string, seen map[reflect.Type]bool, out *[]UnknownKey) {
	for ft.Kind() == reflect.Pointer {
		ft = ft.Elem()
	}
	value = resolveYAMLNode(value)
	if value == nil {
		return
	}
	switch value.Kind {
	case yaml.MappingNode:
		if ft.Kind() == reflect.Struct {
			walkUnknownKeys(value, ft, prefix, seen, out)
		}
	case yaml.SequenceNode:
		if ft.Kind() != reflect.Slice {
			return
		}
		elem := ft.Elem()
		for elem.Kind() == reflect.Pointer {
			elem = elem.Elem()
		}
		if elem.Kind() != reflect.Struct {
			return
		}
		for _, item := range value.Content {
			if item = resolveYAMLNode(item); item != nil && item.Kind == yaml.MappingNode {
				walkUnknownKeys(item, elem, prefix, seen, out)
			}
		}
	}
}

// yamlFields maps a struct's yaml key names to their fields, skipping fields
// excluded from serialization.
func yamlFields(t reflect.Type) map[string]reflect.StructField {
	fields := make(map[string]reflect.StructField, t.NumField())
	if t.Kind() != reflect.Struct {
		return fields
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue // unexported
		}
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		fields[name] = f
	}
	return fields
}

// nestedKeyHome reports where an unknown key would be valid one level deeper,
// as "parent.key", or "" when no nested struct declares it. Parents are
// scanned in sorted order so the suggestion is deterministic.
func nestedKeyHome(name string, known map[string]reflect.StructField) string {
	parents := make([]string, 0, len(known))
	for parent := range known {
		parents = append(parents, parent)
	}
	sort.Strings(parents)
	for _, parent := range parents {
		ft := known[parent].Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() != reflect.Struct {
			continue
		}
		if _, ok := yamlFields(ft)[name]; ok {
			return parent + "." + name
		}
	}
	return ""
}

// maxSuggestionDistance caps how far a typo may be from a known key before the
// suggestion becomes noise rather than help.
const maxSuggestionDistance = 3

// closestKey returns the known key nearest to name, or "" when nothing is
// close enough to suggest confidently.
func closestKey(name string, known map[string]reflect.StructField) string {
	candidates := make([]string, 0, len(known))
	for candidate := range known {
		candidates = append(candidates, candidate)
	}
	return ClosestString(name, candidates)
}

// ClosestString returns the candidate nearest to name by edit distance, or ""
// when nothing is close enough to suggest confidently. It backs every
// "did you mean" in the tool — config keys and CLI values alike — so all of
// them share one notion of "close".
func ClosestString(name string, candidates []string) string {
	best, bestDist := "", maxSuggestionDistance+1
	for _, candidate := range candidates {
		d := editDistance(name, candidate)
		// Prefer the lexically smaller candidate on ties so suggestions are
		// stable regardless of input order.
		if d < bestDist || (d == bestDist && candidate < best) {
			best, bestDist = candidate, d
		}
	}
	if bestDist > maxSuggestionDistance {
		return ""
	}
	return best
}

// ClosestStrings returns every candidate at the smallest edit distance from
// name, when that distance is at most maxDistance, sorted and capped at limit.
// Callers that act on a match use it to tell one clear match from a tie.
func ClosestStrings(name string, candidates []string, maxDistance, limit int) []string {
	var best []string
	bestDist := maxDistance + 1
	for _, candidate := range candidates {
		d := editDistance(name, candidate)
		switch {
		case d < bestDist:
			best, bestDist = []string{candidate}, d
		case d == bestDist && !slices.Contains(best, candidate):
			best = append(best, candidate)
		}
	}
	sort.Strings(best)
	if len(best) > limit {
		best = best[:limit]
	}
	return best
}

// editDistance is the Levenshtein distance between two short strings.
func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}
