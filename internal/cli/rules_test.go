package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

// TestRulesReachTheCommands runs the commands themselves: that the flags, the
// brain.yaml key and the output lines are wired to the rules.
func TestRulesReachTheCommands(t *testing.T) {
	newRegistry(t)
	exiter := cli.OsExiter
	cli.OsExiter = func(int) {} // a failing lint exits the process
	t.Cleanup(func() { cli.OsExiter = exiter })
	root := t.TempDir()
	for rel, content := range map[string]string{
		".multi/brain.yaml": "name: b\ntaxonomy:\n  dirs: [tooling]\n",
		"tooling/new.md":    "---\ntype: reference\nstatus: deprecated\nsummary: superseded\naliases: [former]\n---\nthe body\n",
		"stray/x.md":        "---\ntype: reference\n---\n",
	} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	run := func(args ...string) string {
		return captureStdout(t, func() { err = runMulti(t, append([]string{"--brain", root}, args...)...) })
	}

	const stray, noSummary = `directory "stray"`, "missing summary"
	if out := run("lint", "--taxonomy"); err == nil || !strings.Contains(out, stray) || strings.Contains(out, noSummary) {
		t.Errorf("lint --taxonomy should report only the stray directory, got %v:\n%s", err, out)
	}
	if out := run("lint"); err == nil || !strings.Contains(out, stray) || !strings.Contains(out, noSummary) {
		t.Errorf("lint should run every rule, got %v:\n%s", err, out)
	}
	if out := run("read", "former"); err != nil || strings.TrimSpace(out) != "the body" {
		t.Errorf("read by alias should print only the body on stdout, got %v:\n%s", err, out)
	}
	if out := run("explore", "superseded", "--bodies", "0"); err != nil || !strings.Contains(out, "- tooling/new.md | [deprecated] superseded\n") {
		t.Errorf("explore should show the status, got %v:\n%s", err, out)
	}
	if run("write", "--dir", "stray", "--title", "Y", "--summary", "s"); err == nil {
		t.Error("write into an unlisted directory should fail")
	}
	if _, statErr := os.Stat(filepath.Join(root, "stray", "y.md")); statErr == nil {
		t.Error("a refused write must leave no file")
	}
}
