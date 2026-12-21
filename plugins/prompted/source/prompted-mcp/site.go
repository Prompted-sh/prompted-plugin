package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// The site this plugin was built for: prompted.sh, or a preview or local test site.
func site() string {
	var config struct {
		Site string `json:"site"`
	}
	json.Unmarshal([]byte(slurp(filepath.Join(pluginDir, "site.json"))), &config)
	s := config.Site
	if s == "" {
		s = "https://prompted.sh"
	}
	return strings.TrimSuffix(s, "/")
}

var userAgent = "prompted-plugin/" + version

// A GET to the site: (HTTP status, body), status 0 when it could not be reached.
func get(address string, timeout time.Duration) (int, string) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return 0, ""
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return 0, ""
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// POSTs JSON to the site, with this computer's login if given: (HTTP status, answer).
func post(path string, body any, token string) (int, obj) {
	if body == nil {
		body = obj{}
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", site()+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var answer obj
	json.Unmarshal(raw, &answer)
	return res.StatusCode, answer
}

// ------------------------------------------------------------------ the Prompted login
//
// The first install on this computer logs it in to the buyer's Prompted account: the site gives a
// login link, the buyer's browser opens on it, the buyer clicks Allow, and this computer gets a token
// (src/lib/agent/device.ts on the site). The token stays in the system's own password store (the
// macOS keychain, the Windows Credential Manager; a 0600 file on Linux), so later installs need
// nothing: the installer asks the site for the install code itself.

func tokenFile() string {
	host := regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(site(), "_")
	return filepath.Join(root, "auth", host+".token")
}

func tokenGet() string {
	if t, ok := credGet(site()); ok {
		return t
	}
	return trim(slurp(tokenFile()))
}

func tokenSet(token string) error {
	if credSet(site(), token) {
		return nil
	}
	os.MkdirAll(filepath.Join(root, "auth"), 0o700)
	if err := os.WriteFile(tokenFile(), []byte(token+"\n"), 0o600); err != nil {
		return fmt.Errorf("Cannot save the Prompted login: %v", err)
	}
	return nil
}

func tokenClear() {
	credDelete(site())
	os.Remove(tokenFile())
}

// The install code for the workflow the buyer named, with this computer's login: (code, "", slug)
// or ("", why, ""); why is "login" when the login is no longer valid.
func installCode(token, workflow string) (string, string, string) {
	st, r := post("/api/plugin/install-code", obj{"workflow": workflow}, token)
	if st == 200 && r != nil && str(r["code"]) != "" {
		return str(r["code"]), "", str(r["slug"])
	}
	if st == 401 {
		return "", "login", ""
	}
	if st == 404 && r != nil {
		if str(r["error"]) == "none" {
			return "", "The user owns no workflows on prompted.sh yet.", ""
		}
		var names []string
		owned, _ := r["owned"].([]any)
		for _, n := range owned {
			names = append(names, str(n))
		}
		return "", "Ask the user which workflow to install. They own: " + strings.Join(names, ", ") + ". Then call install_workflow with its name.", ""
	}
	return "", fmt.Sprintf("Could not reach %s (HTTP %d). Check the internet connection and try again.", site(), st), ""
}

// Starts this program again as one of its own background jobs, in its own session, so it outlives
// this server and the agent's turn. Its output goes to the plugin's log.
func spawn(env []string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Join(root, "logs"), 0o755)
	logf, err := os.OpenFile(filepath.Join(root, "logs", "plugin.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = logf, logf
	return startDetached(cmd)
}

func launch(code, lng string) (obj, error) {
	// A finished or failed earlier run: stop its installer before starting again.
	if pid, err := strconv.Atoi(trim(slurp(filepath.Join(runDir, "plugin-installer.pid")))); err == nil && pid > 0 {
		stopProcess(pid)
	}
	setStage("pixi")
	if err := spawn([]string{"PROMPTED_INSTALL_CODE=" + code}, "_bootstrap", "-", lng); err != nil {
		return nil, fmt.Errorf("Cannot start the installer: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	return status(), nil
}

// Logs this computer in, in the background: opens the browser, waits for Allow, then installs.
func loginThenInstall(workflow, lng string) (obj, error) {
	// The first card is drawn before the login names the workflow: read its steps by the name the
	// buyer gave. Read again after the login, for the workflow the account owns.
	if guess := findSlug(workflow); guess != "" {
		fetchPlan(guess)
	}
	if err := startLogin(stageFile, lng, "PROMPTED_WORKFLOW="+workflow); err != nil {
		return nil, err
	}
	time.Sleep(300 * time.Millisecond)
	return status(), nil
}

// Asks the site for a login link and starts the background half (loginWait), which opens it and waits
// for Allow. `stage` is the file the login reports to; `extra` tells the background half what comes after.
func startLogin(stage, lng string, extra ...string) error {
	st, r := post("/api/plugin/login?lang="+url.QueryEscape(lng), obj{}, "")
	if st != 200 || r == nil || str(r["device_code"]) == "" || str(r["url"]) == "" {
		return fmt.Errorf("Could not reach %s to log in (HTTP %d). Check the internet connection and try again.", site(), st)
	}
	if err := writeFile(filepath.Join(runDir, "login-url"), str(r["url"])+"\n"); err != nil {
		return fmt.Errorf("Cannot write to %s: %v", runDir, err)
	}
	os.Remove(filepath.Join(runDir, "login-code"))
	if !browserHere() && str(r["user_code"]) != "" {
		// Known now, so the agent's first answer already gives the link and the code.
		writeFile(filepath.Join(runDir, "login-code"), str(r["user_code"])+"\n")
	}
	setStageIn(stage, "login")
	// The background half opens the browser, once it knows whether it can listen on this computer.
	interval, expires := 2, 600
	if v, ok := r["interval"].(float64); ok && v > 0 {
		interval = int(v)
	}
	if v, ok := r["expires_in"].(float64); ok && v > 0 {
		expires = int(v)
	}
	// The device code and the workflow go in the environment, not on the command line.
	env := []string{
		"PROMPTED_DEVICE_CODE=" + str(r["device_code"]),
		"PROMPTED_USER_CODE=" + str(r["user_code"]),
		"PROMPTED_LOGIN_URL=" + str(r["url"]),
		"PROMPTED_LOGIN_INTERVAL=" + strconv.Itoa(interval),
		"PROMPTED_LOGIN_EXPIRES=" + strconv.Itoa(expires),
	}
	if err := spawn(append(env, extra...), "_login", lng); err != nil {
		return fmt.Errorf("Cannot start the login: %v", err)
	}
	return nil
}

// Whether the browser this opens is on this computer: not over SSH, and on Linux a desktop to show
// it on. An agent in the cloud or in a terminal elsewhere has none, and its buyer compares codes.
func browserHere() bool {
	for _, v := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if os.Getenv(v) != "" {
			return false
		}
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	return true
}

var secretRe = regexp.MustCompile(`^[A-Za-z0-9_\-]{30,100}$`)

// Listens on 127.0.0.1 for the browser coming back after Allow (src/lib/agent/device.ts on the
// site). Each code it brings is swapped for the token at once; a wrong one (any web page can send
// the browser here) gets nothing and stops nothing. Every visit then goes on to the login page, which
// says whether this computer is connected.
func serveCallback(ln net.Listener, device, loginURL string, tokens chan<- string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if code := r.URL.Query().Get("code"); secretRe.MatchString(code) {
			st, answer := post("/api/plugin/login/poll", obj{"device_code": device, "loopback_code": code}, "")
			if st == 200 && answer != nil && str(answer["status"]) == "ok" && str(answer["token"]) != "" {
				select {
				case tokens <- str(answer["token"]):
				default:
				}
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, loginURL, http.StatusFound)
	})
	(&http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
}

// The background half of the login: opens the browser, waits for the buyer's Allow, then installs.
func loginWait(lng string) {
	if os.Getenv(kitLoginEnv) != "" {
		stageFile = kitStage
	}
	device := os.Getenv("PROMPTED_DEVICE_CODE")
	userCode := os.Getenv("PROMPTED_USER_CODE")
	loginURL := os.Getenv("PROMPTED_LOGIN_URL")
	workflow := os.Getenv("PROMPTED_WORKFLOW")
	interval, _ := strconv.Atoi(os.Getenv("PROMPTED_LOGIN_INTERVAL"))
	expires, _ := strconv.Atoi(os.Getenv("PROMPTED_LOGIN_EXPIRES"))
	if interval <= 0 {
		interval = 2
	}
	if expires <= 0 {
		expires = 600
	}
	until := time.Now().Add(time.Duration(expires) * time.Second)

	// On this computer: listen on a free local port and tell the site, so Allow comes back here and
	// the token can only reach this computer. The site must know the port before the page opens.
	tokens := make(chan string, 1)
	loopback, opened := false, false
	if browserHere() {
		if ln, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
			port := ln.Addr().(*net.TCPAddr).Port
			st, r := post("/api/plugin/login/poll", obj{"device_code": device, "loopback_port": port}, "")
			if st == 200 && r != nil && str(r["status"]) == "pending" {
				loopback = true
				stopListening = func() { ln.Close() }
				go serveCallback(ln, device, loginURL, tokens)
			} else {
				ln.Close()
			}
		}
	}
	if loopback {
		opened = true
		if err := openBrowser(loginURL); err != nil {
			// No browser here after all: the buyer opens the link elsewhere and compares codes.
			post("/api/plugin/login/poll", obj{"device_code": device, "loopback_port": 0}, "")
			loopback = false
		}
	}
	if !loopback {
		// The agent shows this code; /connect shows it too and asks the buyer to check they match.
		if userCode != "" {
			writeFile(filepath.Join(runDir, "login-code"), userCode+"\n")
		}
		if !opened {
			openBrowser(loginURL)
		}
	}

	for time.Now().Before(until) {
		select {
		case token := <-tokens:
			finishLogin(token, workflow, lng)
			return
		case <-time.After(time.Duration(interval) * time.Second):
		}
		st, answer := post("/api/plugin/login/poll", obj{"device_code": device}, "")
		if st != 200 || answer == nil {
			continue
		}
		s := str(answer["status"])
		if s == "pending" {
			continue
		}
		if s == "ok" && str(answer["token"]) != "" {
			finishLogin(str(answer["token"]), workflow, lng)
			return
		}
		if s == "expired" {
			// Used: the browser just brought the token to this computer.
			select {
			case token := <-tokens:
				finishLogin(token, workflow, lng)
				return
			case <-time.After(3 * time.Second):
			}
		}
		if s == "denied" {
			setStage("failed The user did not allow Prompted in the browser.")
		} else {
			setStage("failed The login link expired.")
		}
		os.Exit(1)
	}
	setStage("failed The login link expired before the user allowed it.")
	os.Exit(1)
}

// Closes the login's port on 127.0.0.1, if it opened one: set by loginWait.
var stopListening = func() {}

// Keeps the token, gets the install code for the workflow the buyer named, and installs it. The port
// closes first: with the token here, nothing more may come back to it (a visit being answered ends).
func finishLogin(token, workflow, lng string) {
	stopListening()
	os.Remove(filepath.Join(runDir, "login-code"))
	if err := tokenSet(token); err != nil {
		setStage("failed " + err.Error())
		os.Exit(1)
	}
	if os.Getenv(kitLoginEnv) != "" {
		setStage("ready") // run_kit, waiting in the chat, goes on with the login
		return
	}
	code, why, slug := installCode(token, workflow)
	if code == "" {
		setStage("failed " + why)
		os.Exit(1)
	}
	fetchPlan(slug)
	setStage("pixi")
	bootstrap(code, lng)
}

var codeRe = regexp.MustCompile(`^[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+$`)

func startInstall(args obj) (obj, error) {
	lng := lang(args)
	s := status()
	switch str(s["phase"]) {
	case "preparing", "starting", "installing":
		return s, nil
	}
	os.MkdirAll(runDir, 0o755)
	os.MkdirAll(filepath.Join(root, "logs"), 0o755)
	for _, f := range []string{"login-url", "login-code", "plugin-plan.json", "plugin-shown", "plugin-asked", "plugin-final.json"} {
		os.Remove(filepath.Join(runDir, f))
	}
	// A code the user pasted from their library page still works.
	if pasted := str(args["code"]); pasted != "" {
		if !codeRe.MatchString(pasted) {
			return nil, errors.New("That install code does not look right. Copy it again from the library page on prompted.sh.")
		}
		// The code names its workflow (the site checks it): its steps go on the first card.
		payload := strings.SplitN(pasted, ".", 2)[0]
		if raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(payload, "=")); err == nil {
			var claims struct {
				S string `json:"s"`
			}
			if json.Unmarshal(raw, &claims) == nil && slugRe.MatchString(claims.S) {
				fetchPlan(claims.S)
			}
		}
		return launch(pasted, lng)
	}
	workflow := str(args["workflow"])
	if token := tokenGet(); token != "" {
		code, why, slug := installCode(token, workflow)
		if code != "" {
			fetchPlan(slug)
			return launch(code, lng)
		}
		if why != "login" {
			return nil, errors.New(why)
		}
		tokenClear()
	}
	return loginThenInstall(workflow, lng)
}

func openPage() (string, error) {
	w := window()
	if w == nil {
		return "", errors.New("No install is running yet. Call install_workflow first.")
	}
	if liveState() == nil {
		return "", errors.New("The install is over and its progress page has closed. Call show_progress for the result.")
	}
	page := w.base + "/progress.html#" + w.key
	openBrowser(page)
	return page, nil
}
