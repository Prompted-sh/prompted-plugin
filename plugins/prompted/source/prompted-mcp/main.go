// Prompted plugin: the MCP server the buyer's agent (Claude Code, Codex, Cursor) talks to.
//
// It installs a workflow bought on prompted.sh with the installer that ships inside this plugin,
// in the background, and reports progress: to the agent as text, and to the chat as a card
// (an MCP App, ui://prompted/progress.html) where the agent's app can draw one.
//
// One small program per system (macOS, Linux, Windows), built by scripts/build-plugin.mjs into the
// plugin's server/ folder (not bin/, which claude.ai refuses): the buyer's computer needs nothing installed for it to answer at once,
// before any Python is there. The heavy work is done by the installer itself (launcher/, Python),
// which this program prepares with pixi (bootstrap.go).
//
// Speaks MCP over stdio: one JSON-RPC message per line. Run with an argument it is one of its own
// background jobs instead (see main below).
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// One card file, three views (the tool result's structuredContent.view says which): the outline of
	// every step when the install starts, a small card as each step starts, and the result at the end.
	// A card can't update itself (agent apps give it no way to hear from the plugin after it is drawn),
	// so the chat shows the install as a sequence of cards.
	uiURI   = "ui://prompted/progress.html"
	uiMIME  = "text/html;profile=mcp-app"
	version = "0.6.1"
)

var (
	pluginDir string // the plugin folder: server/ is inside it
	home      string
	root      string // ~/.prompted
	runDir    string // ~/.prompted/run
)

type obj = map[string]any

var instructions = strings.Join([]string{
	"Prompted installs AI workflows the user bought on prompted.sh.",
	"When the user asks to install a Prompted workflow, call install_workflow with the workflow's name.",
	"The first time on this computer it opens the user's browser to connect their Prompted account: tell them to click Allow there.",
	"install_workflow does everything, checked, in ~/.prompted.",
	"It draws a card with every step. Then call install_status with wait 50, again and again:",
	"it waits on its own, so never use sleep, Bash or a timer to wait. Each time it says a step started,",
	"call show_step once (it draws a small card for that step). When it says",
	"the install is installed or failed, call show_progress once for the result card.",
	"If your app shows no cards, call open_installer_page.",
	"Prompted Library workflows (Year Wrapped, for example) need no install: when the user asks to run one, or to",
	"carry on with one they ran before, call run_kit with its name and follow the instructions it returns.",
}, " ")

func cardMeta() obj { return obj{"ui": obj{"resourceUri": uiURI}, "ui/resourceUri": uiURI} }

func emptySchema() obj { return obj{"type": "object", "properties": obj{}} }

func langSchema() obj {
	return obj{"type": "string", "enum": []string{"en", "it"}, "description": "The user's language."}
}

var tools = []obj{
	{
		"name":  "run_kit",
		"title": "Run a Prompted Library workflow",
		"description": "Gets a Prompted Library workflow by name (for example Year Wrapped) with the files it uses, and returns the " +
			"instructions to follow now, in this chat. Nothing is installed. The first time on this computer it opens the user's " +
			"browser to connect their Prompted account (they click Allow).",
		"inputSchema": obj{
			"type": "object",
			"properties": obj{
				"kit":  obj{"type": "string", "description": "The workflow's name, as the user said it (for example Year Wrapped)."},
				"lang": langSchema(),
			},
			"required": []string{"kit"},
		},
		"annotations": obj{"title": "Run a Prompted Library workflow", "readOnlyHint": false, "openWorldHint": true},
	},
	{
		"name":  "install_workflow",
		"title": "Install a Prompted workflow",
		"description": "Installs a workflow the user owns on prompted.sh, by its name. The first time on this computer it opens " +
			"the user's browser to connect their Prompted account (they click Allow), then installs. " +
			"Runs in the background (about 5 minutes the first time) and returns at once with the progress so far.",
		"inputSchema": obj{
			"type": "object",
			"properties": obj{
				"workflow": obj{"type": "string", "description": "The workflow's name, as the user said it (for example YouTube Content Machine)."},
				"code":     obj{"type": "string", "description": "Only if the user pasted an install code from their library page."},
				"lang":     langSchema(),
			},
		},
		"annotations": obj{"title": "Install a Prompted workflow", "readOnlyHint": false, "openWorldHint": true},
		"_meta":       cardMeta(),
	},
	{
		"name":  "install_status",
		"title": "Prompted install progress",
		"description": "Where the Prompted install is: each step, the health check, and what to do next. " +
			"With wait, it waits up to that many seconds for the next step to start before answering: " +
			"use it instead of sleeping between checks.",
		"inputSchema": obj{
			"type": "object",
			"properties": obj{
				"wait": obj{"type": "integer", "minimum": 0, "maximum": 55, "description": "Seconds to wait for progress (0 to 55)."},
			},
		},
		"annotations": obj{"title": "Prompted install progress", "readOnlyHint": true},
		// No card here: a status call that waits would draw a card that sits empty until it answers.
		"_meta": obj{"ui": obj{"visibility": []string{"model", "app"}}},
	},
	{
		"name":  "show_step",
		"title": "Prompted install step",
		"description": "Draws a small card for the install step that just started: its name and what it does. " +
			"Call it once each time install_status says a step started.",
		"inputSchema": emptySchema(),
		"annotations": obj{"title": "Prompted install step", "readOnlyHint": true},
		"_meta":       cardMeta(),
	},
	{
		"name":  "show_progress",
		"title": "Show the Prompted result",
		"description": "Shows the result card: every step with its check, or where the install stopped and why. Call it once when " +
			"install_status says the install is installed or failed.",
		"inputSchema": emptySchema(),
		"annotations": obj{"title": "Show the Prompted result", "readOnlyHint": true},
		"_meta":       cardMeta(),
	},
	{
		"name":        "open_installer_page",
		"title":       "Open the Prompted progress page",
		"description": "Opens the install progress in the user's browser. Only for apps that cannot show the Prompted card.",
		"inputSchema": emptySchema(),
		"annotations": obj{"title": "Open the Prompted progress page", "readOnlyHint": true},
	},
}

func lang(args obj) string {
	if l, _ := args["lang"].(string); l == "en" || l == "it" {
		return l
	}
	return "en"
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return fmt.Sprintf("%v", t)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func textResult(text string) obj {
	return obj{"content": []obj{{"type": "text", "text": text}}}
}

// What the agent reads (text) and what the card draws (structuredContent, with `view`: outline,
// step or result).
func toolResult(s obj, view string, step obj) obj {
	out := copyObj(s)
	// Until every step has its card the agent hears "installing": an agent told "installed" skips
	// straight to the result card, and the steps it had not drawn yet never get one.
	if view != "result" && s["started"] != nil {
		if p := str(s["phase"]); p == "installed" || p == "failed" {
			out["phase"] = "installing"
		}
	}
	text := summary(out)
	if step != nil {
		text = fmt.Sprintf("Showing the card for step %v of %v: %s.\n\nNext: %s", step["number"], step["total"], str(step["title"]), str(out["next"]))
		out["step"] = step
	}
	out["view"] = view
	return obj{"content": []obj{{"type": "text", "text": text}}, "structuredContent": out}
}

func showStep() obj {
	s := status()
	step, _ := s["started"].(obj)
	if step != nil {
		writeFile(filepath.Join(runDir, "plugin-shown"), fmt.Sprintf("%v\n", step["number"]))
		os.Remove(filepath.Join(runDir, "plugin-asked"))
		s = status()
		// Another step started meanwhile: say so plainly, or the agent takes "call show_step" for the
		// call it just made and goes back to install_status, and that step never gets its card.
		if more, _ := s["started"].(obj); more != nil {
			s["next"] = fmt.Sprintf("Drew the card for step %v of %v. Step %v of %v (%s) has started too: call show_step again now for its card.",
				step["number"], step["total"], more["number"], more["total"], str(more["title"]))
		}
	} else {
		// Asked again with no new step: the one running now, or the last one that had its card.
		steps := s["steps"].([]obj)
		i := -1
		for k, st := range steps {
			if str(st["status"]) == "run" {
				i = k
				break
			}
		}
		if i < 0 {
			n := shown()
			if n == 0 {
				n = 1
			}
			i = n - 1
		}
		if i >= len(steps) {
			i = len(steps) - 1
		}
		step = copyObj(steps[i])
		step["number"] = i + 1
		step["total"] = len(steps)
	}
	return toolResult(s, "step", step)
}

func callTool(name string, args obj) (obj, error) {
	if args == nil {
		args = obj{}
	}
	switch name {
	case "run_kit":
		text, err := runKit(args)
		if err != nil {
			return nil, err
		}
		return textResult(text), nil
	case "install_workflow":
		s, err := startInstall(args)
		if err != nil {
			return nil, err
		}
		return toolResult(s, "outline", nil), nil
	case "install_status":
		s := waitStatus(args["wait"])
		// Asked again while a step still waits for its card: install_status answers at once then, so
		// say outright that nothing moves on until show_step is called.
		if st, _ := s["started"].(obj); st != nil {
			asked := filepath.Join(runDir, "plugin-asked")
			n, times, _ := strings.Cut(trim(slurp(asked)), ":")
			count := 1
			if n == fmt.Sprint(st["number"]) {
				fmt.Sscan(times, &count)
				count++
			}
			writeFile(asked, fmt.Sprintf("%v:%d\n", st["number"], count))
			if count > 1 {
				s["next"] = fmt.Sprintf("The card for step %v of %v (%s) has not been drawn yet, and install_status answers at once until it is. "+
					"Call show_step now (not install_status).", st["number"], st["total"], str(st["title"]))
			}
		}
		return toolResult(s, "status", nil), nil
	case "show_step":
		return showStep(), nil
	case "show_progress":
		// Called while a step that already ran still has no card (it finished a second after the one
		// before): that card comes first, then the finished card.
		s := status()
		if s["started"] == nil {
			return toolResult(s, "result", nil), nil
		}
		r := showStep()
		sc := r["structuredContent"].(obj)
		st := sc["step"].(obj)
		next := fmt.Sprintf("Drew the card for step %v of %v first. ", st["number"], st["total"])
		if sc["started"] != nil {
			next += "Call show_step now for the next step's card."
		} else {
			next += "Now call show_progress again for the finished card."
		}
		sc["next"] = next
		r["content"] = []obj{{"type": "text", "text": fmt.Sprintf("Showing the card for step %v of %v: %s.\n\nNext: %s", st["number"], st["total"], str(st["title"]), next)}}
		return r, nil
	case "open_installer_page":
		page, err := openPage()
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("Opened the Prompted progress page in the browser (%s).", page)), nil
	}
	return nil, fmt.Errorf("Unknown tool %s", name)
}

// ------------------------------------------------------------------ MCP

var out = bufio.NewWriter(os.Stdout)

func send(v obj) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.Encode(v) // one line, ending in \n
	out.Flush()
}

func reply(id json.RawMessage, result any) { send(obj{"jsonrpc": "2.0", "id": id, "result": result}) }
func replyError(id json.RawMessage, code int, msg string) {
	send(obj{"jsonrpc": "2.0", "id": id, "error": obj{"code": code, "message": msg}})
}

func serve() {
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadString('\n')
		line = strings.TrimSpace(line)
		if line != "" {
			handle(line)
		}
		if err != nil {
			return
		}
	}
}

func handle(line string) {
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal([]byte(line), &msg) != nil {
		replyError(json.RawMessage("null"), -32700, "Parse error")
		return
	}
	if len(msg.ID) == 0 || string(msg.ID) == "null" {
		return // notifications need no answer
	}
	var params obj
	json.Unmarshal(msg.Params, &params)
	if params == nil {
		params = obj{}
	}
	id := msg.ID
	switch msg.Method {
	case "initialize":
		pv := str(params["protocolVersion"])
		if pv == "" {
			pv = "2025-06-18"
		}
		reply(id, obj{
			"protocolVersion": pv,
			"capabilities":    obj{"tools": obj{}, "resources": obj{}},
			"serverInfo":      obj{"name": "prompted", "title": "Prompted", "version": version},
			"instructions":    instructions,
		})
	case "ping":
		reply(id, obj{})
	case "tools/list":
		reply(id, obj{"tools": tools})
	case "tools/call":
		args, _ := params["arguments"].(obj)
		result, err := safeCall(str(params["name"]), args)
		if err != nil {
			reply(id, obj{"content": []obj{{"type": "text", "text": err.Error()}}, "isError": true})
		} else {
			reply(id, result)
		}
	case "resources/list":
		reply(id, obj{"resources": []obj{{"uri": uiURI, "name": "Prompted install progress", "mimeType": uiMIME}}})
	case "resources/templates/list":
		reply(id, obj{"resourceTemplates": []obj{}})
	case "resources/read":
		if str(params["uri"]) != uiURI {
			replyError(id, -32002, "Resource not found")
			return
		}
		html := slurp(filepath.Join(pluginDir, "ui", "progress.html"))
		if html == "" {
			html = "<p>Prompted</p>"
		}
		reply(id, obj{"contents": []obj{{"uri": uiURI, "mimeType": uiMIME, "text": html, "_meta": obj{"ui": obj{"prefersBorder": true}}}}})
	case "prompts/list":
		reply(id, obj{"prompts": []obj{}})
	default:
		replyError(id, -32601, "Method not found: "+msg.Method)
	}
}

// A tool that panics answers with the error instead of taking the server down.
func safeCall(name string, args obj) (result obj, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return callTool(name, args)
}

func setup() {
	exe, err := os.Executable()
	if err == nil {
		if real, e := filepath.EvalSymlinks(exe); e == nil {
			exe = real
		}
		pluginDir = filepath.Dir(filepath.Dir(exe))
	}
	home, _ = os.UserHomeDir()
	root = os.Getenv("PROMPTED_HOME")
	if root == "" {
		root = filepath.Join(home, ".prompted")
	}
	runDir = filepath.Join(root, "run")
}

func main() {
	setup()
	// Its own background jobs, started detached by the server so they outlive it and the agent's turn.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "_bootstrap": // _bootstrap - <lang> (the install code comes in the environment: see launch)
			if len(os.Args) == 4 {
				bootstrap(os.Args[2], os.Args[3])
				return
			}
		case "_login": // _login <lang> (the rest comes in the environment: see startLogin)
			if len(os.Args) == 3 {
				loginWait(os.Args[2])
				return
			}
		case "run": // run <kit> [lang]
			if len(os.Args) == 3 || len(os.Args) == 4 {
				os.Exit(runCommand(os.Args[2:]))
			}
		case "--version":
			fmt.Println(version)
			return
		}
		fmt.Fprintln(os.Stderr, "prompted: the Prompted plugin's MCP server. Your agent starts it; run it with no arguments.")
		os.Exit(2)
	}
	serve()
}
