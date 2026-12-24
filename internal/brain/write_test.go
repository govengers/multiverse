package brain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// putFile puts a file into the brain behind Write's back.
func putFile(t *testing.T, b *Brain, rel, content string) {
	t.Helper()
	abs := filepath.Join(b.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWriteLimitsNameLength(t *testing.T) {
	b := newBrain(t)
	atLimit, over := strings.Repeat("a", MaxNameLen), strings.Repeat("a", MaxNameLen+1)

	if _, err := b.Write(WriteParams{Title: atLimit, Dir: "d", Summary: "s"}); err != nil {
		t.Errorf("a name at the limit should pass: %v", err)
	}
	for name, p := range map[string]WriteParams{
		"title": {Title: over, Dir: "d"},
		"path":  {Path: "d/" + over + ".md"},
		"force": {Title: over, Dir: "d", Force: true}, // lifts nothing for a note that does not exist
		// ß becomes ss: the file name counts, not the title.
		"slug longer than title": {Title: strings.Repeat("ß", MaxNameLen/2+1), Dir: "d"},
	} {
		p.Summary = "s"
		_, err := b.Write(p)
		if err == nil || !strings.Contains(err.Error(), "the limit is 80") || !strings.Contains(err.Error(), "--summary") {
			t.Errorf("%s: expected a rejection that says what to do, got %v", name, err)
		}
	}
	// The limit binds the file name: directories and the heading may be longer.
	if _, err := b.Write(WriteParams{Path: "a-long-directory/another-long-directory/" + atLimit, Title: over + " heading", Summary: "s"}); err != nil {
		t.Errorf("a short --path should allow a long --title: %v", err)
	}
}

func TestWriteForceOverwritesALegacyLongName(t *testing.T) {
	b := newBrain(t)
	rel := "d/" + strings.Repeat("a", MaxNameLen+1) + ".md"
	putFile(t, b, rel, "---\nsummary: old\n---\n")

	if _, err := b.Write(WriteParams{Path: rel, Summary: "new"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("without --force the existing note should be reported, got %v", err)
	}
	if _, err := b.Write(WriteParams{Path: rel, Summary: "new", Force: true}); err != nil {
		t.Errorf("--force should rewrite a note from before the limit: %v", err)
	}
}

func TestWriteForceKeepsAliases(t *testing.T) {
	b := newBrain(t)
	putFile(t, b, "d/new.md", `---
summary: old
aliases: [former, "Smith, John", "a [b]", "say \"hi\"", 'back\slash', "null", "x: y"]
---
`)

	if _, err := b.Write(WriteParams{Path: "d/new.md", Summary: "rewritten", Force: true}); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"former", "Smith, John", "a [b]", `say "hi"`, `back\slash`, "null", "x: y"} {
		if rel, err := b.Resolve(alias); err != nil || rel != "d/new.md" {
			t.Errorf("Resolve(%q) = %q, %v after an overwrite", alias, rel, err)
		}
	}
	if n, err := b.Load("d/new.md"); err != nil || n.FMErr != nil || n.FM.Summary != "rewritten" {
		t.Errorf("overwritten note = %+v, %v", n, err)
	}

	putFile(t, b, "d/broken.md", "---\nsummary: a: b\naliases: [gone]\n---\n")
	if _, err := b.Write(WriteParams{Path: "d/broken.md", Summary: "s", Force: true}); err == nil || !strings.Contains(err.Error(), "aliases would be lost") {
		t.Errorf("aliases that cannot be read must not be dropped, got %v", err)
	}
}
