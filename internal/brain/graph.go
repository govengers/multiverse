package brain

import (
	"regexp"
	"slices"
	"strings"
)

var wikilinkRe = regexp.MustCompile(`\[\[([^\]\[]+)\]\]`)

// extractLinks returns the target note names referenced by [[wikilinks]] in text,
// stripping any |alias or #heading suffix.
func extractLinks(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range wikilinkRe.FindAllStringSubmatch(text, -1) {
		t := m[1]
		if i := strings.IndexAny(t, "|#"); i >= 0 {
			t = t[:i]
		}
		t = strings.TrimSpace(t)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Links returns the outgoing wikilink targets of a note (by name).
func (b *Brain) Links(rel string) ([]string, error) {
	n, err := b.Load(rel)
	if err != nil {
		return nil, err
	}
	return extractLinks(n.Body), nil
}

// linkIndex finds the notes a wikilink points at, the way Resolve does: by the
// slug key of the file name, so a link survives whatever case or spacing it was
// written in, and by front-matter alias when no file carries that name.
type linkIndex struct {
	names   map[string][]string // slug key of the file name
	aliases map[string][]string // slug of the alias
	exact   map[string][]string // the alias as written
}

func indexLinks(notes []*Note) linkIndex {
	ix := linkIndex{names: map[string][]string{}, aliases: map[string][]string{}, exact: map[string][]string{}}
	add := func(m map[string][]string, key, rel string) {
		if key != "" && !slices.Contains(m[key], rel) {
			m[key] = append(m[key], rel)
		}
	}
	for _, n := range notes {
		add(ix.names, slugKey(n.Rel), n.Rel)
		for _, a := range n.FM.Aliases {
			a = aliasName(a)
			add(ix.exact, a, n.Rel)
			add(ix.aliases, Slugify(a), n.Rel)
		}
	}
	return ix
}

func aliasName(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), ".md") }

// byAlias returns the notes that list q as an alias. The exact text goes first:
// "C++" and "C#" share a slug, and other scripts have none. Then the whole slug,
// where "CI/CD" is a name, and last the part after the slash, where it is a path.
func (ix linkIndex) byAlias(q string) []string {
	q = aliasName(q)
	if t := ix.exact[q]; len(t) > 0 {
		return t
	}
	if t := ix.aliases[Slugify(q)]; len(t) > 0 {
		return t
	}
	return ix.aliases[slugKey(q)]
}

// targets returns every note the link may mean; more than one when notes share a name.
func (ix linkIndex) targets(link string) []string {
	if t := ix.names[slugKey(link)]; len(t) > 0 {
		return t
	}
	return ix.byAlias(link)
}

// Backlinks returns the notes that link to the given note, by name or by alias.
// The note itself need not be indexed: one in an ignored directory still has a name.
func (b *Brain) Backlinks(rel string) ([]string, error) {
	notes, err := b.loadAll()
	if err != nil {
		return nil, err
	}
	ix := indexLinks(notes)
	target := slugKey(rel)
	// On a case-insensitive filesystem rel may carry another casing than the file.
	isTarget := func(t string) bool { return strings.EqualFold(t, rel) }
	var out []string
	for _, n := range notes {
		if n.Rel == rel {
			continue
		}
		for _, link := range extractLinks(n.Body) {
			if slugKey(link) == target || slices.ContainsFunc(ix.targets(link), isTarget) {
				out = append(out, n.Rel)
				break
			}
		}
	}
	return out, nil
}

// Orphans returns content notes that no other note links to — the link graph is
// the index, so an unlinked content note is a navigation dead spot.
func (b *Brain) Orphans() ([]string, error) {
	notes, err := b.loadAll()
	if err != nil {
		return nil, err
	}
	ix := indexLinks(notes)
	linked := map[string]bool{}
	for _, n := range notes {
		for _, link := range extractLinks(n.Body) {
			for _, rel := range ix.targets(link) {
				linked[rel] = true
			}
		}
	}
	var out []string
	for _, n := range notes {
		if b.IsContent(n) && !linked[n.Rel] {
			out = append(out, n.Rel)
		}
	}
	return out, nil
}
