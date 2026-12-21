package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Prompted Library workflows: a set of instructions and a few files, no install. run_kit gets one from
// the site with this computer's login, saves its files in ~/.prompted/kits/<slug>, and hands the agent
// the instructions. What the workflow makes goes in ~/Prompted/<slug>, where the user can find it and
// a later run (a quarterly check-in) finds its settings again.

const (
	kitStage    = "kit-login"          // the stage file of a login started by run_kit
	kitLoginEnv = "PROMPTED_KIT_LOGIN" // tells the background half that no install follows
)

// How long run_kit waits for Allow before it answers: under the minute agents give a tool.
var kitLoginWait = 45 * time.Second

type kitFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type kitAnswer struct {
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Apps         []string  `json:"apps"`
	Instructions string    `json:"instructions"`
	Files        []kitFile `json:"files"`
}

// How the agent asks for the same workflow again: with the tool, or with the command it ran (runCommand).
var again = "call run_kit again with the same name"

var errLogin = errors.New("login")

// `prompted run <kit> [lang]`: run_kit for the chat that has just added the plugin, whose tools only load
// in the next one. The site's Run buttons use it, so one message adds Prompted and runs the workflow.
func runCommand(args []string) int {
	again = "run the same command again"
	kitLoginWait = 100 * time.Second // agents give a command two minutes
	request := obj{"kit": args[0]}
	if len(args) > 1 {
		request["lang"] = args[1]
	}
	text, err := runKit(request)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Println(text)
	return 0
}

func fetchKit(token, name, lng string) (kitAnswer, error) {
	var kit kitAnswer
	st, r := post("/api/plugin/kit", obj{"kit": name, "lang": lng}, token)
	switch {
	case st == 200 && r != nil:
		raw, _ := json.Marshal(r)
		if json.Unmarshal(raw, &kit) != nil || !slugRe.MatchString(kit.Slug) || kit.Instructions == "" {
			return kit, fmt.Errorf("%s sent a workflow this plugin cannot read. Update the Prompted plugin and try again.", site())
		}
		return kit, nil
	case st == 401:
		return kit, errLogin
	case st == 403 && r != nil && str(r["error"]) == "not_member":
		return kit, fmt.Errorf("%q is for Prompted Library members, and the account connected here is not one. The user can join here: %s", str(r["name"]), str(r["url"]))
	case st == 404 && r != nil && str(r["error"]) == "which":
		var names []string
		list, _ := r["kits"].([]any)
		for _, n := range list {
			names = append(names, str(n))
		}
		return kit, errors.New("No Prompted Library workflow with that name. Ask the user which one to run: " + strings.Join(names, ", ") + ". Then ask for it by its name.")
	}
	return kit, fmt.Errorf("Could not get the workflow from %s (HTTP %d). Check the internet connection and try again.", site(), st)
}

func runKit(args obj) (string, error) {
	name, lng := str(args["kit"]), lang(args)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return "", fmt.Errorf("Cannot write to %s: %v", runDir, err)
	}
	if token := tokenGet(); token != "" {
		kit, err := fetchKit(token, name, lng)
		if err == nil {
			return openKit(kit)
		}
		if !errors.Is(err, errLogin) {
			return "", err
		}
		tokenClear()
	}
	// A login already waiting for Allow (from the call before this one) goes on: a second link would
	// leave the user with two pages open. Links last 10 minutes.
	file := filepath.Join(runDir, kitStage)
	info, err := os.Stat(file)
	started := err != nil || trim(slurp(file)) != "login" || time.Since(info.ModTime()) > 9*time.Minute
	if started {
		os.Remove(filepath.Join(runDir, "login-code"))
		if err := startLogin(kitStage, lng, kitLoginEnv+"=1"); err != nil {
			return "", err
		}
	}
	for until := time.Now().Add(kitLoginWait); time.Now().Before(until); time.Sleep(500 * time.Millisecond) {
		now, why, _ := strings.Cut(trim(slurp(file)), " ")
		switch now {
		case "ready":
			kit, err := fetchKit(tokenGet(), name, lng)
			if err != nil {
				if errors.Is(err, errLogin) {
					os.Remove(file)
					return "", errors.New("The Prompted login did not work. To log in once more, " + again + ".")
				}
				return "", err
			}
			return openKit(kit)
		case "failed":
			os.Remove(file)
			return "", errors.New(why + " If the user wants to try once more, " + again + ".")
		}
		if started && exists(filepath.Join(runDir, "login-code")) {
			break // the user has to compare codes: tell them now. The next call waits for their Allow.
		}
	}
	return loginMessage(), nil
}

func loginMessage() string {
	url, code := trim(slurp(filepath.Join(runDir, "login-url"))), trim(slurp(filepath.Join(runDir, "login-code")))
	if code != "" {
		return fmt.Sprintf("The user has to connect their Prompted account. Give them this link: %s and this code: %s. "+
			"They click Allow only if the page shows the same code. Then %s.", url, code, again)
	}
	return fmt.Sprintf("A Prompted page is open in the user's browser. Ask them, in one short sentence, to log in there and click Allow "+
		"(if no page opened: %s). Then %s.", url, again)
}

// Saves the kit's files and writes what the agent reads.
func openKit(kit kitAnswer) (string, error) {
	dir := filepath.Join(root, "kits", kit.Slug)
	work := filepath.Join(home, "Prompted", kit.Slug)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "", fmt.Errorf("Cannot write to %s: %v", work, err)
	}
	// Only the kit's own copy is replaced: the user's settings and results are in the working folder.
	os.RemoveAll(dir)
	var names []string
	for _, f := range kit.Files {
		if !filepath.IsLocal(filepath.FromSlash(f.Path)) {
			return "", fmt.Errorf("%s sent a file with a wrong path: %s", site(), f.Path)
		}
		file := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return "", fmt.Errorf("Cannot write to %s: %v", dir, err)
		}
		if err := writeFile(file, f.Content); err != nil {
			return "", fmt.Errorf("Cannot write to %s: %v", dir, err)
		}
		names = append(names, f.Path)
	}
	lines := []string{
		fmt.Sprintf("Prompted Library workflow: %s. Follow the instructions below now, in the user's language.", kit.Name),
		fmt.Sprintf("The working folder is %s: read and save settings and results there, whatever folder this chat is in.", work),
	}
	if len(names) > 0 {
		lines = append(lines, fmt.Sprintf("\"This skill's folder\" is %s. It holds: %s. Copy a file from there to the working folder before you change it, "+
			"and never over one that is already there.", dir, strings.Join(names, ", ")))
	}
	if len(kit.Apps) > 0 {
		lines = append(lines, fmt.Sprintf("It needs %s. If you have no tools for it, first tell the user how to connect it (Claude: Settings, Connectors. "+
			"ChatGPT and Codex: Settings, Apps), then to ask for this workflow again in a new chat, and stop.", strings.Join(kit.Apps, ", ")))
	}
	return strings.Join(lines, "\n") + "\n\n" + kit.Instructions, nil
}
