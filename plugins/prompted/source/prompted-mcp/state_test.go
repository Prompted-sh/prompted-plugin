package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A home with a workflow installed the way Apollo is: its skill in ~/.agents/skills/apollo, its
// files in ~/Apollo, and the skill naming that folder.
func fakeInstall(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	home = h
	runDir = filepath.Join(h, ".prompted", "run")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(runDir, 0o755))
	must(os.WriteFile(filepath.Join(runDir, "plugin-plan.json"), []byte("{}"), 0o644))
	old := time.Now().Add(-time.Minute)
	must(os.Chtimes(filepath.Join(runDir, "plugin-plan.json"), old, old))
	skill := filepath.Join(h, ".agents", "skills", "apollo")
	must(os.MkdirAll(skill, 0o755))
	must(os.MkdirAll(filepath.Join(h, "Apollo", "Apollo-kit"), 0o755))
	must(os.MkdirAll(filepath.Join(h, "Apollo", "Apollo-extra-voce"), 0o755))
	skillText := []byte(
		"Work from `" + filepath.Join(h, "Apollo", "Apollo-kit") + "`: every path is relative to it.\n" +
			"For the voice, work from `" + filepath.Join(h, "Apollo") + "`, which holds both.\n" +
			"Never touch `/etc/hosts` or `" + filepath.Join(h, "missing") + "`.\n")
	must(os.WriteFile(filepath.Join(skill, "SKILL.md"), skillText, 0o644))
	// The installer adds the same skill for Claude Code too.
	must(os.MkdirAll(filepath.Join(h, ".claude", "skills", "apollo"), 0o755))
	must(os.WriteFile(filepath.Join(h, ".claude", "skills", "apollo", "SKILL.md"), skillText, 0o644))
	return h
}

func installed(first string) obj {
	return obj{"phase": "installed", "first_run": obj{"claude": first}}
}

// The buyer may run the install from the Claude app's chat, which runs in the cloud: there Claude
// needs the buyer's permission for the folders on their computer before it can start the workflow.
// The next step names every folder the workflow uses and asks for them in one request.
func TestInstalledNamesTheWorkflowFolders(t *testing.T) {
	h := fakeInstall(t)
	next := nextStep(installed("configura Apollo"), plan{})

	skill := filepath.Join(h, ".agents", "skills", "apollo")
	apollo := filepath.Join(h, "Apollo")
	// The app's request expires if the user is not at the computer to click it: Claude must say how
	// to ask again.
	for _, want := range []string{skill, apollo, "one request", "Allow for this session", "expires", "try again", "Add folder"} {
		if !strings.Contains(next, want) {
			t.Errorf("next step does not mention %q:\n%s", want, next)
		}
	}
	// ~/Apollo/Apollo-kit is inside ~/Apollo: asking for ~/Apollo covers it.
	if strings.Contains(next, filepath.Join(apollo, "Apollo-kit")+",") || strings.Contains(next, filepath.Join(apollo, "Apollo-kit")+".") {
		t.Errorf("next step asks for a folder inside another one:\n%s", next)
	}
	// The same skill is installed for several agents: one copy is enough to read, so the request
	// names one folder for it (not the one in ~/.claude, Claude's own settings).
	for _, not := range []string{"/etc/hosts", filepath.Join(h, "missing"), filepath.Join(h, ".claude")} {
		if strings.Contains(next, not) {
			t.Errorf("next step names %q, which is not a workflow folder:\n%s", not, next)
		}
	}
	// It still starts the workflow right away, in this conversation.
	if !strings.Contains(next, "configura Apollo") || !strings.Contains(next, "right here") {
		t.Errorf("next step no longer starts the workflow here:\n%s", next)
	}
}

func TestInstalledCommandNamesItsSkillFolder(t *testing.T) {
	h := fakeInstall(t)
	next := nextStep(installed("/apollo"), plan{})
	if !strings.Contains(next, filepath.Join(h, ".agents", "skills", "apollo")) || !strings.Contains(next, filepath.Join(h, "Apollo")) {
		t.Errorf("next step does not name the command's folders:\n%s", next)
	}
}

func TestWorkflowFolders(t *testing.T) {
	h := fakeInstall(t)
	got := workflowFolders([]string{filepath.Join(h, ".claude", "skills", "apollo", "SKILL.md"), filepath.Join(h, ".agents", "skills", "apollo", "SKILL.md")})
	want := []string{filepath.Join(h, ".agents", "skills", "apollo"), filepath.Join(h, "Apollo")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("workflowFolders = %v, want %v", got, want)
	}
	// A skill only Claude Code has is still named: there is no other copy to read.
	only := filepath.Join(h, ".claude", "skills", "only", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(only), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(only, []byte("no folders"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := workflowFolders([]string{only}); len(got) != 1 || got[0] != filepath.Dir(only) {
		t.Errorf("workflowFolders(only in ~/.claude) = %v", got)
	}
}
