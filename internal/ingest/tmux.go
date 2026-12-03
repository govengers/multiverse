package ingest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// SessionName is the dedicated tmux session that hosts the steered Claude agent.
const SessionName = "multi-ingest"

// ClaudeWrapper is the command the session's claude starts under (INGESTER_CLAUDE_WRAPPER,
// split on whitespace, e.g. "vibemon-env" for an auth proxy that supplies its own
// base URL and key). Empty: claude runs on the machine's Claude Code login. Set it,
// like INGESTER_BRAIN, on the Stop-hook command and any cron entry.
var ClaudeWrapper = strings.Fields(os.Getenv("INGESTER_CLAUDE_WRAPPER"))

// authVars route Claude Code away from its own login: a base URL (an auth proxy, a
// gateway) or a credential the triggering session happened to run with. They are
// never inherited, so the route is ClaudeWrapper's, whichever session's Stop hook
// started the ingester.
var authVars = []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}

// unsetInherited is the shell prefix that drops every HERDR_* variable and the
// authVars before claude starts. An already-running tmux server hands its global
// env (possibly started from a herdr pane or a proxied session) to new sessions,
// which cmd.Env cannot reach.
var unsetInherited = `unset $(env | grep -o '^HERDR_[A-Za-z0-9_]*') ` + strings.Join(authVars, " ") + `; `

// EnsureSession makes sure the dedicated tmux session is alive with an interactive
// Claude (Sonnet; the machine's login unless ClaudeWrapper routes it) running in the target brain's dir. It is
// recursion-guarded (MULTI_INGEST=1) so its own Stop event cannot re-trigger
// ingestion; the runner settings add no hooks but do not disable the global ones.
// It never sees HERDR_* (the hook runs in a herdr pane), otherwise herdr's
// SessionStart hook registers it as that pane's agent, and never the authVars.
// A dead session is recreated.
func EnsureSession() error {
	if _, err := exec.LookPath("tmux"); err != nil {
		return fmt.Errorf("tmux not found on PATH: %w", err)
	}
	if SessionAlive() {
		return nil
	}
	if err := writeRunnerSettings(); err != nil {
		return err
	}
	brainDir, err := BrainDir()
	if err != nil {
		return err
	}
	launch := unsetInherited + launchCommand(ClaudeWrapper, claudePath(), runnerSettings())
	cmd := exec.Command("tmux", "new-session", "-d",
		"-s", SessionName,
		"-x", "220", "-y", "50",
		"-c", brainDir,
		"-e", "MULTI_INGEST=1",
		"sh", "-c", launch)
	cmd.Env = withoutInherited(os.Environ()) // a tmux server started here must not inherit them
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("tmux new-session: %v: %s", err, out)
	}
	time.Sleep(6 * time.Second) // let the TUI boot before we steer it
	return nil
}

// launchCommand is the shell command that execs claude, under wrapper when one is set.
func launchCommand(wrapper []string, claude, settings string) string {
	var b strings.Builder
	b.WriteString("exec")
	for _, w := range wrapper {
		fmt.Fprintf(&b, " %q", w)
	}
	fmt.Fprintf(&b, " %q --model sonnet --dangerously-skip-permissions --settings %q", claude, settings)
	return b.String()
}

// withoutInherited returns env minus every HERDR_* entry and the authVars.
func withoutInherited(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, "HERDR_") && !slices.Contains(authVars, name) {
			out = append(out, kv)
		}
	}
	return out
}

// SessionAlive reports whether the ingestion session exists.
func SessionAlive() bool {
	return exec.Command("tmux", "has-session", "-t", SessionName).Run() == nil
}

// PaneLoggedOut reports whether the steered Claude answered with its logged-out
// banner. A long-lived TUI can lose its OAuth session while a freshly started
// claude still reads valid credentials, so the cure is a restart.
func PaneLoggedOut() bool {
	out, err := exec.Command("tmux", "capture-pane", "-t", SessionName, "-p").Output()
	return err == nil && strings.Contains(string(out), "Please run /login")
}

// KillSession terminates the ingestion session.
func KillSession() error {
	return exec.Command("tmux", "kill-session", "-t", SessionName).Run()
}

// SteerJob clears the session's context and points it at the job's prompt file.
func SteerJob(promptPath string) error {
	if err := submitPrompt("/clear"); err != nil {
		return err
	}
	time.Sleep(1500 * time.Millisecond)
	instr := fmt.Sprintf("Execute the brain ingestion job described in @%s — follow it exactly, and finish by writing the report file it specifies.", promptPath)
	return submitPrompt(instr)
}

// submitPrompt types text into the input and reliably submits it. The Claude TUI
// often drops an Enter that arrives right after the text lands, so we resend Enter
// until the input box no longer shows our text (verified by reading the pane).
func submitPrompt(text string) error {
	if err := sendLiteral(text); err != nil {
		return err
	}
	marker := submitMarker(text)
	for attempt := 0; attempt < 6; attempt++ {
		time.Sleep(1200 * time.Millisecond)
		if err := sendEnter(); err != nil {
			return err
		}
		time.Sleep(800 * time.Millisecond)
		if !inputShows(marker) {
			return nil // input box cleared → submitted
		}
	}
	return fmt.Errorf("could not submit prompt to %s (input never cleared)", SessionName)
}

// submitMarker is a short, stable prefix of typed text, used to detect whether it is
// still sitting unsent in the input box.
func submitMarker(text string) string {
	t := strings.TrimSpace(text)
	if len(t) > 24 {
		t = t[:24]
	}
	return t
}

// inputShows reports whether the session's input line (the last ❯ prompt) still
// contains the marker — i.e. the text has not been submitted yet.
func inputShows(marker string) bool {
	out, err := exec.Command("tmux", "capture-pane", "-t", SessionName, "-p").Output()
	if err != nil {
		return false
	}
	lines := strings.Split(string(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "❯") {
			return strings.Contains(lines[i], marker)
		}
	}
	return strings.Contains(string(out), marker)
}

func sendLiteral(text string) error {
	return exec.Command("tmux", "send-keys", "-t", SessionName, "-l", text).Run()
}

func sendEnter() error {
	return exec.Command("tmux", "send-keys", "-t", SessionName, "Enter").Run()
}

// claudePath locates the claude binary.
func claudePath() string {
	home, _ := os.UserHomeDir()
	if c := filepath.Join(home, ".local", "bin", "claude"); isFileExec(c) {
		return c
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	return "claude"
}
