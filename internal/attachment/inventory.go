package attachment

import (
	"fmt"
	"slices"
)

// Inventory combines choices across chapters before the website copies
// static/. An ordinary download can share a file with a citation. A page
// excluded as a source, however, cannot also be a working navigation link.
type Inventory struct {
	Files map[string]bool
	pages map[string]bool
}

func (i *Inventory) Visit(file string, included bool) {
	if i.Files == nil {
		i.Files = make(map[string]bool)
	}
	i.Files[file] = i.Files[file] || included
}

func (i *Inventory) Navigation(file string) {
	if i.pages == nil {
		i.pages = make(map[string]bool)
	}
	i.pages[file] = true
}

func (i *Inventory) Conflicts() []string {
	var conflicts []string
	for page := range i.pages {
		if included, seen := i.Files[page]; seen && !included {
			conflicts = append(conflicts, page)
		}
	}
	slices.Sort(conflicts)
	return conflicts
}

func NavigationConflict(page string) error {
	return fmt.Errorf("%s is both a website link and an excluded source. Remove the link or publish the page separately", page)
}
