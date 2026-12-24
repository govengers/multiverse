package brain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func taxBrain(t *testing.T) *Brain {
	t.Helper()
	b, err := Init(t.TempDir(), Settings{
		Name:     "tax",
		Taxonomy: Taxonomy{Types: []string{"reference", "pattern"}, Statuses: []string{"active", "draft"}},
	}, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	return b
}

func TestWriteRejectsUnknownType(t *testing.T) {
	b := taxBrain(t)
	_, err := b.Write(WriteParams{Title: "X", Dir: "d", Summary: "s", Type: "bogus"})
	if err == nil || !strings.Contains(err.Error(), "taxonomy") {
		t.Fatalf("expected taxonomy rejection, got %v", err)
	}
	if _, err := b.Write(WriteParams{Title: "X", Dir: "d", Summary: "s", Type: "pattern", Status: "draft"}); err != nil {
		t.Fatalf("allowed values should pass: %v", err)
	}
}

func TestLintFlagsTaxonomyDrift(t *testing.T) {
	b := taxBrain(t)
	bad := "---\ntype: gotcha\nstatus: someday\nsummary: s\n---\n# Bad\n"
	if err := os.MkdirAll(filepath.Join(b.Root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Root, "d", "bad.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := b.Lint(LintOptions{Taxonomy: true})
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	if len(rep.Findings) != 2 {
		t.Fatalf("expected type+status findings, got %+v", rep.Findings)
	}
}

func TestOpenTaxonomyAcceptsAnything(t *testing.T) {
	b := newBrain(t) // no taxonomy configured
	if _, err := b.Write(WriteParams{Title: "X", Dir: "d", Summary: "s", Type: "whatever", Tags: []string{"domain"}}); err != nil {
		t.Fatalf("open taxonomy should accept any type: %v", err)
	}
}

func dirBrain(t *testing.T) *Brain {
	t.Helper()
	b := newBrain(t)
	putFile(t, b, ".multi/brain.yaml", "taxonomy:\n  dirs: [tooling, journals/, Formula Student]\n")
	b, err := Open(b.Root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWriteKeepsNewNotesInListedDirs(t *testing.T) {
	b := dirBrain(t)
	for name, p := range map[string]WriteParams{
		"unknown dir":        {Title: "X", Dir: "misc"},
		"unknown dir, meta":  {Title: "X", Dir: "misc", Type: "meta"},
		"unknown path":       {Path: "misc/x.md"},
		"root":               {Title: "X"},
		"root as a dot":      {Title: "X", Dir: "."},
		"root as a slash":    {Title: "X", Dir: "/"},
		"moc in unknown dir": {Title: "X", Dir: "misc", Type: "moc"},
		"hub in root":        {Title: "X", Type: "hub"},
		"force":              {Title: "X", Dir: "misc", Force: true},
	} {
		p.Summary = "s"
		_, err := b.Write(p)
		if err == nil || !strings.Contains(err.Error(), "tooling|journals") {
			t.Errorf("%s: expected a rejection naming the allowed directories, got %v", name, err)
		}
	}
	for name, p := range map[string]WriteParams{
		"listed":            {Title: "A", Dir: "tooling"},
		"listed, any case":  {Title: "B", Dir: "Tooling"},
		"nested":            {Title: "C", Dir: "journals/2026/q4"},
		"listed with space": {Title: "G", Dir: "Formula Student"},
		"template":          {Title: "D", Dir: "templates"},
		"root navigation":   {Title: "E", Type: "moc"},
		"root governance":   {Title: "F", Type: "meta"},
		"overwrite in root": {Path: "home.md", Force: true},
	} {
		p.Summary = "s"
		if _, err := b.Write(p); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWriteWithoutListedDirsGoesAnywhere(t *testing.T) {
	b := newBrain(t)
	for _, p := range []WriteParams{{Title: "In Root"}, {Title: "X", Dir: "anything"}} {
		p.Summary = "s"
		if _, err := b.Write(p); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
}

func TestLintFlagsStrayDirs(t *testing.T) {
	b := dirBrain(t)
	putFile(t, b, "misc/stray.md", "---\ntype: meta\nsummary: s\n---\n")
	putFile(t, b, "tooling/fine.md", "---\ntype: reference\nsummary: s\n---\n")
	putFile(t, b, "Formula Student/legacy.md", "---\ntype: reference\nsummary: s\n---\n")
	rep, err := b.Lint(LintOptions{Taxonomy: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].Path != "misc/stray.md" || rep.Findings[0].Rule != "taxonomy" {
		t.Fatalf("only the note in the unlisted directory should be flagged, got %+v", rep.Findings)
	}
}
