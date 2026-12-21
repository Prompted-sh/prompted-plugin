package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A site that hands out one kit, and a computer already logged in to it.
func fakeSite(t *testing.T, code int, answer obj) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/plugin/kit" || r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(server.Close)
	t.Setenv("PROMPTED_KEYCHAIN", "off")
	home = t.TempDir()
	root = filepath.Join(home, ".prompted")
	runDir = filepath.Join(root, "run")
	pluginDir = filepath.Join(home, "plugin")
	os.MkdirAll(pluginDir, 0o755)
	os.MkdirAll(filepath.Join(root, "auth"), 0o700)
	writeFile(filepath.Join(pluginDir, "site.json"), `{"site":"`+server.URL+`"}`)
	writeFile(tokenFile(), "secret")
}

func TestRunKitSavesFilesAndKeepsTheUsersOwn(t *testing.T) {
	fakeSite(t, 200, obj{"slug": "year-wrapped-planner", "name": "Year Wrapped", "apps": []string{"Google Calendar"},
		"instructions": "Do the thing.", "files": []obj{{"path": "story.html", "content": "<p>"}, {"path": "state/a.csv", "content": "a"}}})
	settings := filepath.Join(home, "Prompted", "year-wrapped-planner", "settings.md")
	os.MkdirAll(filepath.Dir(settings), 0o755)
	writeFile(settings, "mine")
	text, err := runKit(obj{"kit": "Year Wrapped"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "kits", "year-wrapped-planner")
	for _, want := range []string{"Do the thing.", "Google Calendar", dir, filepath.Dir(settings)} {
		if !strings.Contains(text, want) {
			t.Errorf("the answer does not say %q:\n%s", want, text)
		}
	}
	if slurp(filepath.Join(dir, "story.html")) != "<p>" || slurp(filepath.Join(dir, "state", "a.csv")) != "a" {
		t.Error("the kit's files were not saved")
	}
	if slurp(settings) != "mine" {
		t.Error("the user's settings were changed")
	}
}

func TestRunKitRefusesAPathOutsideItsFolder(t *testing.T) {
	fakeSite(t, 200, obj{"slug": "x", "name": "X", "instructions": "i", "files": []obj{{"path": "../../evil", "content": "no"}}})
	if _, err := runKit(obj{"kit": "x"}); err == nil || exists(filepath.Join(root, "evil")) {
		t.Fatalf("a path outside the kit's folder was accepted (%v)", err)
	}
}

func TestRunKitSaysWhyItCannot(t *testing.T) {
	fakeSite(t, 403, obj{"error": "not_member", "name": "Year Wrapped", "url": "https://prompted.sh/x"})
	if _, err := runKit(obj{"kit": "x"}); err == nil || !strings.Contains(err.Error(), "https://prompted.sh/x") {
		t.Errorf("not a member: %v", err)
	}
	fakeSite(t, 404, obj{"error": "which", "kits": []string{"Year Wrapped"}})
	if _, err := runKit(obj{"kit": "x"}); err == nil || !strings.Contains(err.Error(), "Year Wrapped") {
		t.Errorf("unknown name: %v", err)
	}
}
