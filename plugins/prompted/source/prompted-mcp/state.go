package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ------------------------------------------------------------------ small helpers

func slurp(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return string(b)
}

func trim(s string) string { return strings.TrimSpace(s) }

func exists(file string) bool { _, err := os.Stat(file); return err == nil }

func writeFile(file, text string) error { return os.WriteFile(file, []byte(text), 0o644) }

func now() int64 { return time.Now().Unix() }

func copyObj(o obj) obj {
	c := make(obj, len(o)+2)
	for k, v := range o {
		c[k] = v
	}
	return c
}

// ------------------------------------------------------------------ the installer's state

type installerWindow struct{ base, key, url string }

var windowRe = regexp.MustCompile(`^(http://127\.0\.0\.1:\d+)/#(.+)$`)

func window() *installerWindow {
	url := trim(slurp(filepath.Join(runDir, "plugin-window.url")))
	m := windowRe.FindStringSubmatch(url)
	if m == nil {
		return nil
	}
	return &installerWindow{base: m[1], key: m[2], url: url}
}

// The installer's own server, on this computer: never through a proxy.
var local = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}}

// The installer's state: from the installer while it runs, else the last state it wrote when the
// install was over (it ends by itself then, see installer/app/prompted/jobs.py autostart).
func installerState() obj {
	if s := liveState(); s != nil {
		return s
	}
	var final obj
	if json.Unmarshal([]byte(slurp(finalFile())), &final) != nil {
		return nil
	}
	return final
}

func finalFile() string { return filepath.Join(runDir, "plugin-final.json") }

func liveState() obj {
	w := window()
	if w == nil {
		return nil
	}
	req, _ := http.NewRequest("GET", w.base+"/api/state", nil)
	req.Header.Set("X-Prompted-Key", w.key)
	res, err := local.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil
	}
	body, _ := io.ReadAll(res.Body)
	var state obj
	if json.Unmarshal(body, &state) != nil {
		return nil
	}
	return state
}

func stage() (string, string) {
	raw := trim(slurp(filepath.Join(runDir, stageFile)))
	if raw == "" {
		return "none", ""
	}
	name, detail, _ := strings.Cut(raw, " ")
	return name, detail
}

// Where this process writes its stage: an install's, or a login started by run_kit (kit.go), which has
// its own so it never hides an install or the result of the last one.
var stageFile = "plugin-stage"

func setStage(text string) { setStageIn(stageFile, text) }

func setStageIn(file, text string) {
	tmp := filepath.Join(runDir, file+".tmp")
	if writeFile(tmp, text+"\n") == nil {
		os.Rename(tmp, filepath.Join(runDir, file))
	}
}

var prep = map[string]string{
	"login":    "Waiting for you to allow Prompted in your browser",
	"pixi":     "Getting the package manager",
	"launcher": "Preparing the installer (the first time takes a minute)",
	"starting": "Starting the installer",
}

// The installer's steps (installer/app/prompted/jobs.py, same ids, titles and order): download and
// runtime, then the workflow's own steps from its manifest (plan below), then link, then the health
// check if the manifest has one.
var stepInfo = map[string][2]string{
	"download": {"Download the workflow", "Fetches this release and checks its SHA-256."},
	"runtime":  {"Install the tools", "The tools the workflow runs on, in their own folder. Nothing system-wide."},
	"link":     {"Make it findable", "Puts the commands where your agent looks for them."},
	"check":    {"Check the setup", "Starts each new tool and checks it. macOS looks at new programs the first time they run, so this can take a minute, once."},
}

func known(id string) obj {
	s := stepInfo[id]
	return obj{"id": id, "title": s[0], "detail": s[1]}
}

var toolNames = map[string]string{"ffmpeg": "ffmpeg", "node": "Node.js"}

type planStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	report string
}

type plan struct {
	Slug  string     `json:"slug,omitempty"`
	Name  string     `json:"name,omitempty"`
	Steps []planStep `json:"steps"`
	Tools []string   `json:"tools,omitempty"`
	Check flag       `json:"check,omitempty"`
}

// A yes/no that also reads the 1 and 0 the plugin's earlier (Perl) server wrote.
type flag bool

func (f *flag) UnmarshalJSON(b []byte) error {
	v := strings.TrimSpace(string(b))
	*f = flag(v == "true" || (v != "0" && v != "false" && v != "null" && v != `""`))
	return nil
}

var (
	slugRe      = regexp.MustCompile(`^[a-z0-9-]+$`)
	nameRe      = regexp.MustCompile(`(?m)^name:\s*["']?(.+?)["']?\s*$`)
	topKeyRe    = regexp.MustCompile(`^[A-Za-z_]+:`)
	stepIDRe    = regexp.MustCompile(`^\s*-\s+id:\s*["']?([\w-]+)`)
	stepFieldRe = regexp.MustCompile(`^\s+(title|detail|report):\s*["']?(.+?)["']?\s*$`)
	exposeRe    = regexp.MustCompile(`(?m)^expose:\s*\[([^\]]*)\]`)
)

// The workflow's manifest, read before the install starts so the first card lists every step. It is
// public on the site (installer/manifests/<slug>/prompted.yaml); a small reader for its `steps:` list
// is enough here. If it can't be read, the card lists the steps every workflow has.
func fetchPlan(slug string) {
	file := filepath.Join(runDir, "plugin-plan.json")
	os.Remove(file)
	if !slugRe.MatchString(slug) {
		return
	}
	code, body := get(site()+"/installer/manifests/"+slug+"/prompted.yaml", 15*time.Second)
	if code != 200 {
		return
	}
	yaml := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(yaml, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "steps:") {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return
	}
	p := plan{Slug: slug, Steps: []planStep{}}
	if m := nameRe.FindStringSubmatch(yaml); m != nil {
		p.Name = m[1]
	}
	var all []*planStep
	var cur *planStep
	for _, l := range lines[start:] {
		if topKeyRe.MatchString(l) {
			break
		}
		if m := stepIDRe.FindStringSubmatch(l); m != nil {
			cur = &planStep{ID: m[1]}
			all = append(all, cur)
			continue
		}
		if m := stepFieldRe.FindStringSubmatch(l); m != nil && cur != nil {
			switch m[1] {
			case "title":
				cur.Title = m[2]
			case "detail":
				cur.Detail = m[2]
			case "report":
				cur.report = m[2]
			}
		}
	}
	has := map[string]bool{}
	if m := exposeRe.FindStringSubmatch(yaml); m != nil {
		for _, t := range strings.Split(m[1], ",") {
			has[trim(t)] = true
		}
	}
	p.Tools = []string{"Python"}
	for _, t := range []string{"ffmpeg", "node"} {
		if has[t] {
			p.Tools = append(p.Tools, toolNames[t])
		}
	}
	for _, s := range all {
		if s.report == "doctor-json" {
			p.Check = true
		}
		if s.report != "" {
			continue
		}
		if s.Title == "" {
			s.Title = s.ID
		}
		p.Steps = append(p.Steps, *s)
	}
	if b, err := json.Marshal(p); err == nil {
		os.WriteFile(file, b, 0o644)
	}
}

func readPlan() plan {
	var p plan
	json.Unmarshal([]byte(slurp(filepath.Join(runDir, "plugin-plan.json"))), &p)
	return p
}

// What "Install the tools" puts in place, from the manifest's `expose` list: Python always.
func toolsDetail(names []string) string {
	if len(names) == 0 {
		names = []string{"Python"}
	}
	if len(names) == 1 {
		return names[0] + ", in its own folder. Nothing system-wide."
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + ", in their own folder. Nothing system-wide."
}

func toolsList(names []string) []any {
	l := make([]any, len(names))
	for i, n := range names {
		l[i] = n
	}
	return l
}

var (
	nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
)

func norm(s string) string { return nonAlnum.ReplaceAllString(strings.ToLower(s), "") }
func words(s string) []string {
	var out []string
	for _, w := range nonAlnum.Split(strings.ToLower(s), -1) {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// The workflow the buyer named, before the login: public/installer/manifests/index.json lists every
// workflow's address and name. Matched like the site does: the same letters and digits, or every word
// the buyer said starting a word of the name ("daily brief" for "Daily content brief").
func findSlug(asked string) string {
	want := norm(asked)
	if want == "" {
		return ""
	}
	var index struct {
		Workflows []struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"workflows"`
	}
	if code, body := get(site()+"/installer/manifests/index.json", 10*time.Second); code == 200 {
		json.Unmarshal([]byte(body), &index)
	}
	for _, w := range index.Workflows {
		if norm(w.Slug) == want || norm(w.Name) == want {
			return w.Slug
		}
	}
	said := words(asked)
	for _, w := range index.Workflows {
		for _, key := range []string{w.Slug, w.Name} {
			parts := words(key)
			all := true
			for _, word := range said {
				found := false
				for _, p := range parts {
					if strings.HasPrefix(p, word) {
						found = true
						break
					}
				}
				if !found {
					all = false
					break
				}
			}
			if all {
				return w.Slug
			}
		}
	}
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(asked), "-"), "-")
}

// Every step this install will run, in order, before the installer has reported any.
func plannedSteps(p plan) []obj {
	steps := []obj{known("download"), known("runtime")}
	if p.Tools != nil {
		steps[1]["detail"] = toolsDetail(p.Tools)
		steps[1]["tools"] = toolsList(p.Tools)
	}
	for _, s := range p.Steps {
		steps = append(steps, obj{"id": s.ID, "title": s.Title, "detail": s.Detail})
	}
	steps = append(steps, known("link"))
	if p.Check {
		steps = append(steps, known("check"))
	}
	return steps
}

// One view of the whole install, for the card and for the agent.
func status() obj {
	stg, detail := stage()
	var state obj
	if stg == "running" {
		state = installerState()
	}
	prepStatus := "run"
	switch stg {
	case "failed":
		prepStatus = "fail"
	case "running":
		prepStatus = "done"
	case "none":
		prepStatus = "wait"
	}
	var prepErr any
	if stg == "failed" {
		prepErr = detail
	}
	steps := []obj{{
		"id": "prepare", "title": "Get ready",
		"detail": "The installer inside the Prompted plugin, with its own Python.",
		"status": prepStatus, "line": prep[stg], "error": prepErr,
	}}
	out := obj{"stage": stg, "phase": "preparing", "site": site()}
	if stg == "login" {
		if url := trim(slurp(filepath.Join(runDir, "login-url"))); url != "" {
			out["login_url"] = url
		}
		// Only when the browser may be on another computer: the buyer checks it against the page.
		if code := trim(slurp(filepath.Join(runDir, "login-code"))); code != "" {
			out["login_code"] = code
		}
	}
	switch {
	case stg == "none":
		out["phase"] = "idle"
	case stg == "failed":
		out["phase"] = "failed"
		out["error"] = detail
	case state != nil:
		phase := str(state["phase"])
		if phase == "ready" {
			phase = "starting"
		}
		out["phase"] = phase
		out["workflow"] = state["workflow"]
		out["lang"] = state["lang"]
		if ce := state["code_error"]; ce != nil && ce != "" && ce != false {
			out["error"] = ce
			out["phase"] = "failed"
		}
		tasks, _ := state["tasks"].([]any)
		for _, t := range tasks {
			task, _ := t.(obj)
			step := obj{}
			for _, k := range []string{"id", "title", "detail", "status", "line", "progress", "error", "seconds"} {
				step[k] = task[k]
			}
			steps = append(steps, step)
		}
		if out["phase"] == "failed" && out["error"] == nil {
			out["error"] = "the installer stopped"
			for _, st := range steps {
				if str(st["status"]) == "fail" {
					e := str(st["error"])
					if e == "" {
						e = "failed"
					}
					out["error"] = str(st["title"]) + ": " + e
					break
				}
			}
		}
		if c := state["check"]; c != nil {
			out["check"] = c
		}
		if f := state["first_run"]; f != nil {
			out["first_run"] = f
		}
		if sys, ok := state["system"].(obj); ok {
			out["agents"] = sys["agents"]
		}
	}
	p := readPlan()
	// Every step is listed from the start, waiting, before the installer reports it.
	have := map[string]bool{}
	for _, st := range steps {
		have[str(st["id"])] = true
	}
	for _, k := range plannedSteps(p) {
		if !have[str(k["id"])] {
			k["status"] = "wait"
			steps = append(steps, k)
		}
	}
	if out["workflow"] == nil && p.Name != "" {
		out["workflow"] = obj{"name": p.Name}
	}
	// The installer names the same tools for every workflow: say what this one puts in place.
	if p.Tools != nil {
		for _, st := range steps {
			if st["id"] == "runtime" {
				st["detail"] = toolsDetail(p.Tools)
				st["tools"] = toolsList(p.Tools)
			}
		}
	}
	done := 0
	for _, st := range steps {
		if str(st["status"]) == "done" {
			done++
		}
	}
	out["steps"] = steps
	out["done"] = done
	out["total"] = len(steps)
	// While the browser waits for Allow, nothing has started yet: the step cards begin after it.
	out["started"] = nil
	if stg != "login" {
		if st := startedStep(steps); st != nil {
			out["started"] = st
		}
	}
	out["next"] = nextStep(out, p)
	return out
}

// The step cards: each step gets one, in order, once it has started (a quick step that already
// finished still gets its card). plugin-shown holds how many steps have had theirs.
func shown() int {
	var n int
	if _, err := fmt.Sscan(trim(slurp(filepath.Join(runDir, "plugin-shown"))), &n); err != nil || n < 0 {
		return 0
	}
	return n
}

func startedStep(steps []obj) obj {
	i := shown()
	if i >= len(steps) {
		return nil
	}
	st := str(steps[i]["status"])
	if st == "" || st == "wait" {
		return nil
	}
	c := copyObj(steps[i])
	c["number"] = i + 1
	c["total"] = len(steps)
	return c
}

// Where installers put skills, in the order to name them: a copy outside ~/.claude (Claude's own
// settings) is the one to ask the user to share.
func skillDirs() []string {
	return []string{filepath.Join(home, ".agents", "skills"), filepath.Join(home, ".codex", "skills"), filepath.Join(home, ".claude", "skills")}
}

// One SKILL.md per skill: the same skill installed for several agents is named once, from the first
// of skillDirs() that has it.
func oneCopyEach(files []string) []string {
	rank := func(f string) int {
		for i, d := range skillDirs() {
			if strings.HasPrefix(f, d+string(filepath.Separator)) {
				return i
			}
		}
		return len(skillDirs())
	}
	best := map[string]string{}
	var order []string
	for _, f := range files {
		name := filepath.Base(filepath.Dir(f))
		if cur, ok := best[name]; !ok {
			best[name] = f
			order = append(order, name)
		} else if rank(f) < rank(cur) {
			best[name] = f
		}
	}
	out := make([]string, 0, len(order))
	for _, n := range order {
		out = append(out, best[n])
	}
	return out
}

func nextStep(s obj, p plan) string {
	phase := str(s["phase"])
	if phase == "idle" {
		return "Nothing is installing. Call install_workflow with the name of the workflow the user wants."
	}
	if s["stage"] == "login" && str(s["login_code"]) != "" {
		return "To connect this computer to their Prompted account, the user opens this link in their browser: " + str(s["login_url"]) + " " +
			"(log in first if it asks). Give them the link and this code, " + str(s["login_code"]) + ", in two short sentences: " +
			"the page shows a code too, and they click Allow only if the two match. Then call install_status with wait 50."
	}
	if s["stage"] == "login" {
		return "A Prompted page opened in the user's browser to connect this computer to their account. Tell them in one short sentence to " +
			"click Allow there (and log in first if it asks). Only if they say no page opened, give them this link: " + str(s["login_url"]) + ". " +
			"Then call install_status with wait 50."
	}
	if st, _ := s["started"].(obj); st != nil {
		return fmt.Sprintf("Step %v of %v (%s) has started and has no card yet. Call show_step now: it draws that card. "+
			"Then call install_status with wait 50 again.", st["number"], st["total"], str(st["title"]))
	}
	if phase == "failed" {
		return "The install stopped: " + str(s["error"]) + ". Call show_progress once, tell the user in one sentence, and offer to try again with install_workflow."
	}
	if phase == "installed" {
		done := "Installed."
		if p.Check {
			done = "Installed and checked."
		}
		fr, _ := s["first_run"].(obj)
		first := str(fr["claude"])
		if first == "" {
			return done + " Call show_progress once (the finished card) and tell the user in one sentence that it is ready."
		}
		start := "The user installed it to start using it now: begin its first step at once, " +
			"without asking whether to start and without asking the user to open a new session."
		if strings.HasPrefix(first, "/") || strings.HasPrefix(first, "$") {
			// A command: the workflow's skill of that name.
			skill := first[1:]
			how := "If " + first + " is not in your skill list yet, run it as soon as the user types it"
			var files []string
			for _, d := range skillDirs() {
				if f := filepath.Join(d, skill, "SKILL.md"); isFile(f) {
					how = "If " + first + " is not in your skill list yet (it was installed during this conversation), read " + f +
						" and follow it as if the user had typed " + first
					files = append(files, f)
					break
				}
			}
			return done + " Call show_progress once (the finished card), tell the user in one sentence that it is ready, then start the workflow's first step, " +
				first + ", right here in this conversation. " + start + " " + how + "." + folderAccess(workflowFolders(files))
		}
		// A sentence ("set up my daily content brief"): the skills this install added answer it.
		since := time.Now().Add(-time.Hour)
		if fi, err := os.Stat(filepath.Join(runDir, "plugin-plan.json")); err == nil {
			since = fi.ModTime()
		}
		var files []string
		for _, d := range skillDirs() {
			matches, _ := filepath.Glob(filepath.Join(d, "*", "SKILL.md"))
			for _, f := range matches {
				if fi, err := os.Stat(f); err == nil && !fi.ModTime().Before(since.Add(-5*time.Second)) {
					files = append(files, f)
				}
			}
		}
		files = oneCopyEach(files)
		how := "The workflow's skill handles it"
		if len(files) > 0 {
			how = "If the workflow's skill is not in your skill list yet (it was installed during this conversation), read " + strings.Join(files, ", ") + " and follow it"
		}
		return done + " Call show_progress once (the finished card), tell the user in one sentence that it is ready, then continue right here as if " +
			"the user had just said \"" + first + "\". " + start + " " + how + "." + folderAccess(workflowFolders(files))
	}
	return fmt.Sprintf("Still installing (%v of %v steps done). Do not run any commands or sleep. Call install_status with wait 50 again.", s["done"], s["total"])
}

// The folders on this computer a freshly installed workflow works in: the folder of each of its
// skills, and the folders in the user's home that those skills name (`/Users/me/Apollo/Apollo-kit`).
// A folder inside another one on the list is left out: access to the outer one covers it.
func workflowFolders(skillFiles []string) []string {
	var dirs []string
	for _, f := range oneCopyEach(skillFiles) {
		dirs = append(dirs, filepath.Dir(f))
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, m := range pathRe.FindAllStringSubmatch(string(b), -1) {
			d := m[1]
			if strings.HasPrefix(d, "~/") {
				d = filepath.Join(home, d[2:])
			}
			d = filepath.Clean(d)
			if strings.HasPrefix(d, home+string(filepath.Separator)) && isDir(d) {
				dirs = append(dirs, d)
			}
		}
	}
	var out []string
	for _, d := range dirs {
		keep := true
		for _, o := range dirs {
			if o != d && strings.HasPrefix(d, o+string(filepath.Separator)) {
				keep = false
				break
			}
		}
		if keep && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

var pathRe = regexp.MustCompile("`((?:/|~/)[^`\\s]+)`")

// In the Claude app's chat the conversation runs in the cloud, and Claude may use a folder on the
// user's computer only once the user allows it. Asked one folder at a time, the user clicks Allow
// again and again, or Claude gives up and sends them to add the folder by hand.
func folderAccess(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	return " The workflow's files are in " + strings.Join(dirs, ", ") + ". If you cannot read and change those folders from here " +
		"(in the Claude app's chat, for example, folders on the user's computer need their permission first), ask for access to them " +
		"in one request, before anything else, and tell the user in one short sentence to click Allow for this session " +
		"(\"Consenti per questa sessione\" in Italian). The request expires if nobody clicks it within a minute or two, and the app may also " +
		"refuse it without showing it: then tell the user they can say \"try again\" (\"riprova\") once they are at the computer, or add " +
		dirs[len(dirs)-1] + " themselves with + then Add folder (\"Aggiungi cartella\"), and carry on once they have."
}

func isFile(f string) bool { fi, err := os.Stat(f); return err == nil && fi.Mode().IsRegular() }

// The status once a step started that has no card yet, the install ended or the login moved on, or
// after `wait` seconds.
func waitStatus(w any) obj {
	wait := 0
	switch v := w.(type) {
	case float64:
		if v >= 0 && v == float64(int(v)) {
			wait = int(v)
		}
	case string:
		fmt.Sscan(v, &wait)
	}
	if wait < 0 {
		wait = 0
	}
	if wait > 55 {
		wait = 55
	}
	s := status()
	stg := s["stage"]
	until := time.Now().Add(time.Duration(wait) * time.Second)
	for time.Now().Before(until) && s["started"] == nil {
		if p := str(s["phase"]); p == "installed" || p == "failed" || p == "idle" {
			break
		}
		time.Sleep(time.Second)
		s = status()
		if s["stage"] != stg && s["stage"] == "login" {
			break
		}
	}
	return s
}

func summary(s obj) string {
	lines := []string{}
	name := "the workflow"
	if wf, ok := s["workflow"].(obj); ok && str(wf["name"]) != "" {
		name = str(wf["name"])
	}
	lines = append(lines, fmt.Sprintf("Prompted install of %s: %s.", name, str(s["phase"])))
	steps, _ := s["steps"].([]obj)
	for _, st := range steps {
		e := ""
		if er := str(st["error"]); er != "" {
			e = " (" + er + ")"
		}
		lines = append(lines, fmt.Sprintf("- %s: %s%s", str(st["title"]), str(st["status"]), e))
	}
	lines = append(lines, "", "Next: "+str(s["next"]))
	return strings.Join(lines, "\n")
}
