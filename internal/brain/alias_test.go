package brain

import (
	"errors"
	"slices"
	"testing"
)

// aliasBrain holds a renamed note, notes whose aliases collide with each other
// or with a file name, and a note that links to all of them.
func aliasBrain(t *testing.T) *Brain {
	t.Helper()
	b := newBrain(t)
	note := func(rel, aliases, body string) {
		t.Helper()
		putFile(t, b, rel, "---\ntype: reference\nsummary: s\naliases: ["+aliases+"]\n---\n"+body+"\n")
	}
	note("tooling/new-name.md", `Old Name, old-name, shared`, "")
	note("tooling/pipelines.md", `"CI/CD", former-dir/builds`, "")
	note("tooling/csharp.md", `"C#"`, "")
	note("tooling/cpp.md", `"C++"`, "")
	note("tooling/tokyo.md", `東京`, "")
	note("tooling/target.md", "", "")
	note("tooling/other.md", `shared, target`, "") // "target" is a file, so this alias never applies
	note("x/dup.md", `only-x`, "")
	note("y/dup.md", "", "")
	note("tooling/linker.md", "", "[[old-name]] [[CI/CD]] [[東京]] [[target]] [[only-x]] [[twice]] [[twin]]")
	note("tooling/twice-a.md", `twice`, "")
	note("tooling/twice-b.md", `twice`, "[[twice]]")
	note("x/twin.md", "", "")
	note("y/twin.md", "", "")
	return b
}

func TestResolveFallsBackToAliases(t *testing.T) {
	b := aliasBrain(t)
	for q, want := range map[string]string{
		"new-name":               "tooling/new-name.md",
		"former-dir/new-name.md": "tooling/new-name.md",
		"old-name":               "tooling/new-name.md",
		"Old Name":               "tooling/new-name.md",
		"OLD NAME":               "tooling/new-name.md",
		"old-name.md":            "tooling/new-name.md",
		"former-dir/old-name":    "tooling/new-name.md",
		"CI/CD":                  "tooling/pipelines.md",
		"ci-cd":                  "tooling/pipelines.md",
		"ci/cd":                  "tooling/pipelines.md",
		"former-dir/builds":      "tooling/pipelines.md",
		"C#":                     "tooling/csharp.md",
		"C++":                    "tooling/cpp.md",
		"東京":                     "tooling/tokyo.md",
		"target":                 "tooling/target.md",
	} {
		if got, err := b.Resolve(q); err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", q, got, err, want)
		}
	}
	var ambiguous *AmbiguousError
	if _, err := b.Resolve("shared"); !errors.As(err, &ambiguous) || len(ambiguous.Matches) != 2 {
		t.Errorf("two notes with one alias should be ambiguous, got %v", err)
	}
	var missing *NotFoundError
	for _, q := range []string{"cd", "nothing", "", "???"} {
		if got, err := b.Resolve(q); !errors.As(err, &missing) {
			t.Errorf("Resolve(%q) = %q, %v; want not found", q, got, err)
		}
	}
}

func TestLinksToAnOldNameStillConnect(t *testing.T) {
	b := aliasBrain(t)
	linked := []string{"tooling/new-name.md", "tooling/pipelines.md", "tooling/tokyo.md", "tooling/target.md", "x/dup.md",
		"tooling/twice-a.md", "tooling/twice-b.md", "x/twin.md", "y/twin.md"}
	notLinked := []string{"tooling/other.md", "tooling/csharp.md", "y/dup.md"}

	orphans, err := b.Orphans()
	if err != nil {
		t.Fatal(err)
	}
	hits, err := b.Explore([]string{"linker"}, ExploreOptions{Top: 5, Hops: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range append(slices.Clone(linked), notLinked...) {
		want := slices.Contains(linked, rel)
		back, err := b.Backlinks(rel)
		if err != nil || slices.Contains(back, "tooling/linker.md") != want {
			t.Errorf("Backlinks(%s) = %v, %v; linked should be %v", rel, back, err, want)
		}
		if slices.Contains(orphans, rel) == want {
			t.Errorf("orphans has %s: %v", rel, !want)
		}
		if reached := slices.ContainsFunc(hits, func(h ExploreHit) bool { return h.Path == rel }); reached != want {
			t.Errorf("explore reached %s: %v", rel, reached)
		}
	}
}

func TestResolveReturnsTheCleanPath(t *testing.T) {
	b := aliasBrain(t)
	for _, q := range []string{"./tooling/new-name.md", "tooling//new-name"} {
		if got, err := b.Resolve(q); err != nil || got != "tooling/new-name.md" {
			t.Errorf("Resolve(%q) = %q, %v", q, got, err)
		}
	}
}

func TestBacklinksOfAnIgnoredNote(t *testing.T) {
	b := newBrain(t)
	b.Settings.Ignore = []string{"vendor"}
	putFile(t, b, "vendor/tool.md", "---\nsummary: s\n---\n")
	putFile(t, b, "tooling/user.md", "---\nsummary: s\n---\n[[tool]]\n")
	if back, err := b.Backlinks("vendor/tool.md"); err != nil || !slices.Equal(back, []string{"tooling/user.md"}) {
		t.Errorf("backlinks = %v, %v", back, err)
	}
}

func TestLinksBetweenNonLatinNames(t *testing.T) {
	b := newBrain(t)
	putFile(t, b, "d/東京.md", "---\nsummary: s\n---\n")
	putFile(t, b, "d/大阪.md", "---\nsummary: s\n---\n[[東京]]\n")
	orphans, err := b.Orphans()
	if err != nil || slices.Contains(orphans, "d/東京.md") || !slices.Contains(orphans, "d/大阪.md") {
		t.Errorf("orphans = %v, %v", orphans, err)
	}
}
