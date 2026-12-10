"""The install itself: one task after another, each one's output kept for the window to show."""

import hashlib
import json
import os
import shutil
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
import zipfile

from . import manifest as manifests
from . import paths, system

LOG_LINES = 600


class Task:
    def __init__(self, tid, title, detail, run):
        self.id, self.title, self.detail, self.run = tid, title, detail, run
        self.status = "wait"  # wait, run, done, fail
        self.line = ""
        self.progress = None  # 0..1 when known
        self.error = None
        self.started = self.ended = None

    def view(self):
        took = None
        if self.started:
            took = round((self.ended or time.time()) - self.started)
        return dict(id=self.id, title=self.title, detail=self.detail, status=self.status, line=self.line,
                    progress=self.progress, error=self.error, seconds=took)


class Installer:
    """Everything one window shows: the workflow, the computer, the tasks and their output."""

    def __init__(self, site, token=None, local_zip=None, local_manifest=None, lang="en"):
        self.site = (site or "https://prompted.sh").rstrip("/")
        self.token, self.local_zip, self.local_manifest = token, local_zip, local_manifest
        self.lang = lang if lang in ("en", "it") else "en"
        self.lock = threading.Lock()
        self.log = []
        self.release = None  # what the site said about the release
        self.manifest = None
        self.folder = None  # ~/.prompted/workflows/<id>/<version>
        self.phase = "ready"  # ready, installing, installed, failed
        self.check = None  # the workflow's health check report
        self.checking = False
        self.connections = {}  # id -> {status, line}
        self.launcher = None
        # The install report (_send_report): on unless the buyer unticks it in the window, or this is set.
        self.report = not os.environ.get("PROMPTED_NO_REPORT")
        self.tasks = [
            Task("download", "Download the workflow", "Fetches this release and checks its SHA-256.", self._download),
            Task("runtime", "Install the tools", "Python, ffmpeg and Node.js, in their own folder. Nothing system-wide.",
                 self._runtime),
        ]
        self.step_tasks_added = False
        self.planned = None  # the manifest as read before the download, for planning only
        self.warm = None  # the background first run of the check, see _warm_up
        self.preview = {}  # name and version, read before anything is installed
        self.code_error = None
        if token:
            threading.Thread(target=self._prepare, daemon=True).start()
        elif local_manifest:
            try:
                self._add_step_tasks(manifests.load(local_manifest))
            except Exception:
                pass  # the download step reports a bad manifest

    # ------------------------------------------------------------ what the window reads
    def _first_run(self, m):
        """What to type first, per agent: the manifest's `first_run`, with its `it:` block over it in Italian."""
        runs = {k: v for k, v in (m.get("first_run") or {}).items() if isinstance(v, str)}
        local = (m.get("first_run") or {}).get(self.lang)
        if isinstance(local, dict):
            runs.update({k: v for k, v in local.items() if isinstance(v, str)})
        return runs

    def view(self):
        with self.lock:
            m = self.manifest or {}
            return dict(
                code_error=self.code_error,
                lang=self.lang,
                phase=self.phase,
                workflow=dict(name=m.get("name") or self.preview.get("name") or (self.planned or {}).get("name")
                              or (self.release or {}).get("name"),
                              version=(self.release or {}).get("version") or self.preview.get("version"),
                              download_mb=(m.get("runtime") or {}).get("download_mb") or self.preview.get("download_mb")
                              or ((self.planned or {}).get("runtime") or {}).get("download_mb")),
                system=self.system,
                tasks=[t.view() for t in self.tasks],
                log=self.log[-LOG_LINES:],
                connections=[self._connection_view(c) for c in m.get("connections", [])],
                check=self.check,
                checking=self.checking,
                first_run=self._first_run(m),
                # The film the window plays: the manifest's `animation`, "flow" unless it says "none".
                # None until the manifest is read.
                animation=(self.manifest or self.planned or {}).get("animation"),
                check_plan=next((st.get("checks", []) for st in m.get("steps", []) if st.get("report")), []),
                launcher=self.launcher,
            )

    @property
    def system(self):
        if not hasattr(self, "_system"):
            platform_name = paths.pixi_platform()
            self._system = dict(os=paths.os_label(), platform=platform_name, supported=platform_name is not None,
                                free_gb=system.free_gb(paths.ROOT), agents=system.agents(),
                                claude_app=system.claude_app() is not None)
        return self._system

    def say(self, text, task=None):
        text = text.rstrip()
        if not text:
            return
        with self.lock:
            self.log.append(text)
            if task:
                task.line = text[-160:]
        try:
            os.makedirs(paths.LOGS, exist_ok=True)
            with open(os.path.join(paths.LOGS, "install.log"), "a", encoding="utf-8") as handle:
                handle.write(text + "\n")
        except OSError:
            pass

    def _ask_site(self):
        """The newest release the install code gives access to. Asked again before downloading,
        because the link to the file in it only works for a few minutes."""
        try:
            with urllib.request.urlopen("%s/api/install/%s" % (self.site, self.token), timeout=30) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            detail = error.read().decode("utf-8", "replace")[:300]
            raise RuntimeError(detail or "the site said %d" % error.code)

    def _prepare(self):
        """Checks the install code and reads the workflow's name, before anything is installed."""
        try:
            release = self._ask_site()
            with urllib.request.urlopen(release["manifest"] + "prompted.yaml", timeout=30) as response:
                import yaml

                data = yaml.safe_load(response.read()) or {}
            self.preview = dict(name=data.get("name"), version=release.get("version"),
                                download_mb=(data.get("runtime") or {}).get("download_mb"))
            self._add_step_tasks(data)
        except Exception as error:
            self.code_error = str(error)

    # ------------------------------------------------------------ running
    def start(self, report=None):
        """Runs every task not done yet, in order, on a background thread. A failed one can be retried.
        `report` is the window's "send an install report" box."""
        if report is not None:
            self.report = bool(report)
        with self.lock:
            if self.phase == "installing":
                return
            self.phase = "installing"
        threading.Thread(target=self._run_all, daemon=True).start()
        # Ask the agent about the accounts now, while the install runs: it takes a few seconds,
        # and the answer is ready by the time the accounts screen opens.
        if not self.connections:
            self.check_connections()

    def _run_all(self):
        for task in self.tasks:
            if task.status == "done":
                continue
            task.status, task.error, task.started, task.ended = "run", None, time.time(), None
            try:
                task.run(task)
                task.status, task.progress = "done", 1
                self._warm_up()
            except Exception as error:  # every failure is shown, with the log above it
                task.status, task.error = "fail", str(error)
                self.say("✗ %s: %s" % (task.title, error), task)
                with self.lock:
                    self.phase = "failed"
                task.ended = time.time()
                self._send_report()
                return
            finally:
                task.ended = task.ended or time.time()
        with self.lock:
            self.phase = "installed"
        self._send_report()

    def _command(self, task, argv, cwd, in_env=True):
        """Runs a program, its output line by line into the task. Fails on a non-zero exit."""
        env = os.environ.copy()
        if in_env:
            prefix = paths.env_prefix(self.folder)
            env["PATH"] = os.pathsep.join(paths.env_path_dirs(prefix) + [env.get("PATH", "")])
            env["CONDA_PREFIX"] = prefix
            search = os.pathsep.join(paths.env_path_dirs(prefix))
            program = shutil.which(argv[0], path=search) or system.find_command(argv[0])
        else:
            program = system.find_command(argv[0]) or argv[0]
        if not program:
            raise RuntimeError("%s was not found" % argv[0])
        args = [program] + [paths.expand(a) if a.startswith("~") else a for a in argv[1:]]
        self.say("$ %s" % " ".join(argv), task)
        env.setdefault("PYTHONUNBUFFERED", "1")
        env["NO_COLOR"] = "1"
        process = subprocess.Popen(args, cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                   stdin=subprocess.DEVNULL, text=True, encoding="utf-8", errors="replace", bufsize=1)
        for raw in process.stdout:
            # Progress bars redraw one line with carriage returns: keep the latest state of it.
            self.say(raw.replace("\r", "\n").strip().split("\n")[-1], task)
        code = process.wait()
        if code != 0:
            raise RuntimeError("%s stopped with exit code %d" % (argv[0], code))

    # ------------------------------------------------------------ the tasks
    def _download(self, task):
        if self.local_zip:
            self.release = dict(version=None, name=None)
            zip_path, manifest_dir = self.local_zip, self.local_manifest
        else:
            self.say("Asking %s for your release" % self.site, task)
            self.release = self._ask_site()
            tmp = tempfile.mkdtemp(prefix="prompted-")
            zip_path = os.path.join(tmp, self.release["filename"])
            self._fetch(task, self.release["url"], zip_path, self.release.get("size"))
            digest = _sha256(zip_path)
            if digest != self.release["sha256"]:
                raise RuntimeError("the download is not the published file (SHA-256 %s, expected %s)"
                                   % (digest, self.release["sha256"]))
            self.say("SHA-256 matches the published release: %s" % digest, task)
            manifest_dir = os.path.join(tmp, "manifest")
            os.makedirs(manifest_dir)
            for name in ("prompted.yaml", "pixi.toml", "pixi.lock"):
                self._fetch(task, self.release["manifest"] + name, os.path.join(manifest_dir, name))

        data = manifests.load(manifest_dir)
        version = self.release.get("version") or "local"
        folder = os.path.join(paths.WORKFLOWS, data["id"], version)
        staging = folder + ".partial"
        shutil.rmtree(staging, ignore_errors=True)
        os.makedirs(staging)
        _unzip(zip_path, staging)
        for name in ("prompted.yaml", "pixi.toml", "pixi.lock"):
            shutil.copy(os.path.join(manifest_dir, name), staging)
        # Keep an environment an earlier run of this same version already installed.
        if os.path.isdir(os.path.join(folder, ".pixi")):
            shutil.move(os.path.join(folder, ".pixi"), os.path.join(staging, ".pixi"))
        shutil.rmtree(folder, ignore_errors=True)
        os.rename(staging, folder)
        self.folder = folder
        with self.lock:
            self.manifest = data
        self.say("Unpacked into %s" % folder, task)
        self._add_step_tasks(data)

    def _fetch(self, task, url, target, size=None):
        request = urllib.request.Request(url, headers={"User-Agent": "prompted-installer"})
        with urllib.request.urlopen(request, timeout=60) as response, open(target, "wb") as out:
            total = size or int(response.headers.get("Content-Length") or 0)
            got, last = 0, 0
            while True:
                chunk = response.read(1 << 16)
                if not chunk:
                    break
                out.write(chunk)
                got += len(chunk)
                if total:
                    task.progress = got / total
                    if got - last > total / 20:
                        last = got
                        task.line = "%s · %.1f of %.1f MB" % (os.path.basename(target), got / 1e6, total / 1e6)

    def _runtime(self, task):
        if not os.path.exists(paths.PIXI):
            raise RuntimeError("pixi is missing from %s: run the install command again" % paths.BIN)
        self._command(task, [paths.PIXI, "install", "--frozen", "--manifest-path",
                             os.path.join(self.folder, self.manifest["runtime"]["pixi"])], self.folder, in_env=False)

    def _add_step_tasks(self, data):
        """The workflow's own steps, laid out as soon as its manifest is read (before Install is
        clicked when the site gives it), so the progress shows every step from the start."""
        self.planned = data
        with self.lock:
            if self.step_tasks_added:
                return
            self.step_tasks_added = True
            for step in data.get("steps", []):
                if step.get("report"):
                    continue  # the health check has its own screen
                self.tasks.append(Task(step["id"], step.get("title", step["id"]), step.get("detail", ""),
                                       lambda task, sid=step["id"]: self._step(task, self._manifest_step(sid))))
            self.tasks.append(Task("link", "Make it findable", "Puts the commands where your agent looks for them.",
                                   self._link))
            if any(step.get("report") == "doctor-json" for step in data.get("steps", [])):
                self.tasks.append(Task("check", "Check the setup", "Starts each new tool and checks it. macOS looks at "
                                       "new programs the first time they run, so this can take a minute, once.",
                                       self._check_task))

    def _manifest_step(self, sid):
        """The step as the downloaded, checked manifest has it: that one is what runs."""
        for step in self.manifest.get("steps", []):
            if step.get("id") == sid:
                return step
        raise RuntimeError("the workflow's manifest has no step %s" % sid)

    def _step(self, task, step):
        cwd = paths.expand(step["cwd"]) if step.get("cwd") else self.folder
        if not os.path.isdir(cwd):
            raise RuntimeError("%s does not exist" % cwd)
        self._command(task, step["run"], cwd, in_env=step.get("in", "env") == "env")

    def _link(self, task):
        prefix = paths.env_prefix(self.folder)
        names = system.expose(prefix, self.manifest.get("expose", []))
        self.say("Linked into %s: %s" % (paths.BIN, ", ".join(names) or "nothing"), task)
        for changed in system.add_bin_to_path():
            self.say("Added %s to PATH in %s" % (paths.BIN, changed), task)
        venv = system.link_compat_venv(self.manifest["compat"].get("venv"), prefix)
        if venv:
            self.say("%s now points at the new environment" % venv, task)
        system.set_current(os.path.dirname(self.folder), os.path.basename(self.folder))
        _save_state(self.manifest["id"], dict(name=self.manifest.get("name"), version=os.path.basename(self.folder),
                                              folder=self.folder, installed=time.strftime("%Y-%m-%dT%H:%M:%S")))

    # ------------------------------------------------------------ after the install
    def _check_step(self):
        return next((s for s in (self.manifest or {}).get("steps", []) if s.get("report") == "doctor-json"), None)

    def _check_command(self):
        """The check's argv and environment, or None while its program is not installed yet."""
        step = self._check_step()
        if not step or not self.folder:
            return None
        prefix = paths.env_prefix(self.folder)
        program = shutil.which(step["run"][0], path=os.pathsep.join(paths.env_path_dirs(prefix)))
        args = [paths.expand(a) if a.startswith("~") else a for a in step["run"][1:]]
        if not program or not all(os.path.exists(a) for a in args if os.sep in a):
            return None
        env = os.environ.copy()
        env["PATH"] = os.pathsep.join(paths.env_path_dirs(prefix) + [env.get("PATH", "")])
        return [program] + args, env

    def _warm_up(self):
        """Starts the check once in the background as soon as it can run. The first start of a fresh
        environment is slow: macOS looks at every new library the first time it loads (about a minute
        for this workflow's speech recognition). Done here, that minute overlaps the steps still to
        come, and the check that ends the install starts warm. Its result is not kept."""
        if self.warm is not None:
            return
        command = self._check_command()
        if not command:
            return

        def work():
            try:
                subprocess.run(command[0], capture_output=True, timeout=300, env=command[1])
            except Exception:
                pass  # the real check reports anything wrong

        self.warm = threading.Thread(target=work, daemon=True)
        self.warm.start()

    def _check_now(self):
        """Runs the workflow's own check and keeps its report."""
        command = self._check_command()
        if not command:
            return
        self.checking = True
        try:
            result = subprocess.run(command[0], capture_output=True, text=True, timeout=180, env=command[1])
            try:
                self.check = json.loads(result.stdout)
            except ValueError:
                last = (result.stderr.strip().splitlines() or ["no output"])[-1]
                raise RuntimeError("the check stopped with exit code %d: %s" % (result.returncode, last))
        except Exception as error:
            self.check = dict(error=str(error))
            self.say("[check] %s" % error)
        self.checking = False

    def _check_task(self, task):
        # A missing tool is a finding (listed on the last screen), not a failed install.
        self._warm_up()
        if self.warm is not None:
            self.warm.join()
        self._check_now()

    def run_check(self):
        """The check on a background thread (opening the installer again later)."""
        if self._check_step() and not self.checking:
            self.checking = True
            threading.Thread(target=self._check_now, daemon=True).start()

    # ------------------------------------------------------------ connections
    def _connection_agent(self, conn):
        """The agent a connection is set up for: the first one it supports that is on this computer."""
        if os.environ.get("PROMPTED_NO_AGENTS"):
            # Development runs with a stand-in HOME: an agent started there looks for a keychain
            # in that folder, and macOS asks the user to reset theirs.
            return None, None
        for agent, how in (conn.get("agents") or {}).items():
            if system.find_command(how["add"][0]):
                return agent, how
        return None, None

    def _app_agent(self, conn):
        """The agent app that can do this connection through a link: the first one on this computer."""
        for agent in (conn.get("agents") or {}):
            if system.agent_app(agent):
                return agent
        return None

    def _connection_text(self, conn, key):
        """A connection's title, detail or needs in the window's language: the manifest may give an
        `it:` block with any of them; what it leaves out stays in English."""
        local = conn.get(self.lang)
        return (local.get(key) if isinstance(local, dict) else None) or conn.get(key)

    def _connection_view(self, conn):
        agent, how = self._connection_agent(conn)
        state = self.connections.get(conn["id"], {})
        app = self._app_agent(conn)
        if app or state.get("confirmed") or state.get("waiting"):
            return dict(id=conn["id"], title=self._connection_text(conn, "title"), detail=self._connection_text(conn, "detail"),
                        needs=self._connection_text(conn, "needs"),
                        app=app, page=bool((conn.get("pages") or {}).get(app)), opened=state.get("opened", False),
                        waiting=state.get("waiting", False), confirmed=state.get("confirmed", False),
                        confirmed_detail=state.get("confirmed_detail"), agent=agent,
                        prompt=state.get("prompt"), manual=state.get("manual", False),
                        signed_in=state.get("confirmed", False), added=None, busy=False, error=None)
        return dict(id=conn["id"], title=self._connection_text(conn, "title"), detail=self._connection_text(conn, "detail"),
                        needs=self._connection_text(conn, "needs"),
                    agent=agent, sign_in=(how or {}).get("sign_in"), sign_in_command=(how or {}).get("sign_in_command"),
                    added=state.get("added"), signed_in=state.get("signed_in"), busy=state.get("busy", False),
                    error=state.get("error"))

    def check_connections(self):
        """Reads from the agent whether each service is added and signed in. Runs in the background:
        an agent checks every server it knows, which takes a few seconds."""
        def work(conn):
            agent, how = self._connection_agent(conn)
            if not agent:
                return
            state = self.connections.setdefault(conn["id"], {})
            if state.get("busy"):
                return
            state["busy"] = True
            argv = how["check"]
            started = time.time()
            try:
                out = subprocess.run([system.find_command(argv[0])] + argv[1:], capture_output=True,
                                     text=True, timeout=90, cwd=paths.USER)
                line = _connection_line(out.stdout + out.stderr, conn["id"])
                state["added"] = bool(line)
                state["signed_in"] = bool(line) and "connected" in line.lower() and "not connected" not in line.lower()
                state["error"] = None
                # One line per check in install.log, so a report of "stuck on accounts" shows what the agent said.
                self.say("[accounts] %s: `%s` exit %d in %.1fs, added=%s signed_in=%s, line: %s"
                         % (conn["id"], " ".join(argv), out.returncode, time.time() - started,
                            state["added"], state["signed_in"], line.strip() or "(none)"))
            except subprocess.TimeoutExpired:
                state["error"] = "%s did not answer within 90 seconds. You can skip this and sign in later." % " ".join(argv)
                self.say("[accounts] %s: `%s` timed out after 90s" % (conn["id"], " ".join(argv)))
            except Exception as error:
                state["error"] = str(error)
                self.say("[accounts] %s: `%s` failed: %s" % (conn["id"], " ".join(argv), error))
            finally:
                state["busy"] = False

        for conn in (self.manifest or self.planned or {}).get("connections", []):
            threading.Thread(target=work, args=(conn,), daemon=True).start()

    def _app_connection(self, cid):
        conn = next((c for c in (self.manifest or {}).get("connections", []) if c["id"] == cid), None)
        agent = self._app_agent(conn or {})
        if not agent:
            raise ValueError("no agent app for this connection")
        return dict(conn, workflow=self.manifest.get("name")), agent

    def connect_in_app(self, cid):
        """Opens the service's page in the agent's app, where the buyer clicks Connect and signs in.
        Nothing to check from here (an app-only buyer has no agent command): the window then offers
        a check by the agent itself, see verify_in_app. Without a page (Codex), a chat walks the buyer
        through connecting and reports back the same way."""
        conn, agent = self._app_connection(cid)
        page = (conn.get("pages") or {}).get(agent)
        state = self.connections.setdefault(cid, {})
        if page:
            system.open_url(page)
            state["opened"] = True
            self.say("[accounts] %s: opened its page in %s" % (cid, agent))
        else:
            state["prompt"] = _connect_prompt(conn, agent, self.lang)
            system.open_agent_link(agent, state["prompt"])
            state["waiting"] = True
            self.say("[accounts] %s: opened %s with the connect prompt" % (cid, agent))

    def verify_in_app(self, cid):
        """Optional: a short chat in which the agent uses the service and tells this window it works."""
        conn, agent = self._app_connection(cid)
        state = self.connections.setdefault(cid, {})
        # Kept so the window can offer it to copy, should the link not open the app.
        state["prompt"] = _check_prompt(conn, self.lang)
        system.open_agent_link(agent, state["prompt"])
        state["waiting"] = True
        self.say("[accounts] %s: opened %s with the check prompt" % (cid, agent))

    def agent_confirmed(self, cid, detail):
        """The agent says the service works: it used it. Called by the helper the agent runs."""
        if not any(c["id"] == cid for c in (self.manifest or {}).get("connections", [])):
            raise ValueError("unknown connection")
        state = self.connections.setdefault(cid, {})
        state.update(waiting=False, confirmed=True, confirmed_detail=(detail or "")[:80])
        self.say("[accounts] %s: confirmed by the agent (%s)" % (cid, detail or "no detail"))

    def _send_report(self, wait=False):
        """Tells prompted.sh how the install went: each step's result and time, the system, which agents
        and agent apps were found, the installer's version. Nothing else from the computer. Shows where
        installs fail on machines nobody tests on. Never blocks or fails the install."""
        if not (self.report and self.token):
            return
        import platform

        from . import VERSION

        body = dict(
            version=VERSION, os=paths.os_label(), arch=platform.machine(), ok=self.phase == "installed",
            agents=[a["id"] for a in system.agents()],
            apps=[a for a in ("claude", "codex") if system.agent_app(a)],
            steps=[dict(id=t.id, status=t.status,
                        ms=int(((t.ended or time.time()) - t.started) * 1000) if t.started else 0) for t in self.tasks],
        )
        url = "%s/api/install/%s/report" % (self.site, self.token)

        def send():
            try:
                _post_json(url, body)
            except Exception as error:
                self.say("[report] not sent: %s" % error)

        thread = threading.Thread(target=send, daemon=True)
        thread.start()
        if wait:
            thread.join(15)

    def confirm_manually(self, cid):
        """The buyer says the service works, without the agent's word: the way on when the app did not
        answer (a link that did not open, an app update, Windows, which has no helper yet)."""
        if not any(c["id"] == cid for c in (self.manifest or {}).get("connections", [])):
            raise ValueError("unknown connection")
        state = self.connections.setdefault(cid, {})
        state.update(waiting=False, confirmed=True, confirmed_detail="", manual=True)
        self.say("[accounts] %s: confirmed by the buyer" % cid)

    def add_connection(self, cid):
        """Registers the service with the agent (its settings only; nothing is sent to the service)."""
        conn = next((c for c in self.manifest.get("connections", []) if c["id"] == cid), None)
        agent, how = self._connection_agent(conn or {})
        if not agent:
            raise ValueError("no agent for this connection")
        state = self.connections.setdefault(cid, {})
        state["busy"], state["error"] = True, None
        argv = how["add"]
        try:
            result = subprocess.run([system.find_command(argv[0])] + argv[1:], capture_output=True, text=True,
                                    timeout=60, cwd=paths.USER)
            text = (result.stdout + result.stderr).strip()
            self.say("[accounts] $ %s (exit %d)\n%s" % (" ".join(argv), result.returncode, text))
            # Adding it twice is not a failure: it is there either way.
            if result.returncode != 0 and "already exists" not in text.lower():
                state["error"] = text.splitlines()[-1] if text else "%s stopped with exit code %d" % (argv[0], result.returncode)
        except subprocess.TimeoutExpired:
            # Before, a hang here left the row busy for good: its button stayed disabled with no message.
            state["error"] = "%s did not answer within 60 seconds. You can skip this and add it later." % argv[0]
            self.say("[accounts] $ %s timed out after 60s" % " ".join(argv))
        except Exception as error:
            state["error"] = str(error)
            self.say("[accounts] $ %s failed: %s" % (" ".join(argv), error))
        finally:
            state["busy"] = False
        self.check_connections()

    def finish(self):
        try:
            self.launcher = system.make_launcher()
        except Exception as error:
            self.say("Could not add the Prompted app: %s" % error)
        return self.launcher


CONNECT_PROMPT = {
    "en": (
        "Please connect {title} to yourself, for the {workflow} I just installed. Talk to me in English.\n\n"
        "1. If you already have {title} tools, call {verify} to check that they work.\n"
        "2. If you don't, walk me through connecting {title}, one step at a time, and wait while I do each one. "
        "In the Claude app it's an official connector: Settings, Plugins, search {title}, Connect, then sign in "
        "in the browser. If it isn't among the official connectors, add it as a custom connector (Settings, Connectors, Add custom connector) with the URL {url}. In other agents, its MCP server is {url}.\n"
        "3. As soon as a {title} tool answers, run this command. It only tells the Prompted installer window "
        "on this computer (127.0.0.1) that {title} works:\n"
        "{helper} {id} \"<my channel name, or '{title} works' if no channel is linked>\""
    ),
    "it": (
        "Collega {title} a te, per lo {workflow} che ho appena installato. Parlami in italiano.\n\n"
        "1. Se hai già gli strumenti di {title}, chiama {verify} per controllare che funzionino.\n"
        "2. Se non li hai, guidami nel collegare {title}, un passaggio alla volta, e aspetta mentre li faccio. "
        "Nell'app Claude è un connettore ufficiale: Impostazioni, Plugin, cerca {title}, Connetti, poi accedi "
        "nel browser. Se non è tra i connettori ufficiali, aggiungilo come connettore personalizzato (Impostazioni, Connettori, Aggiungi connettore personalizzato) con l'URL {url}. In altri agenti, il suo server MCP è {url}.\n"
        "3. Appena uno strumento di {title} risponde, esegui questo comando. Dice solo alla finestra "
        "dell'installer di Prompted su questo computer (127.0.0.1) che {title} funziona:\n"
        "{helper} {id} \"<il nome del mio canale, o '{title} funziona' se non c'è un canale collegato>\""
    ),
}


CHECK_PROMPT = {
    "en": (
        "Check that {title} works for the {workflow}: call {verify}. Talk to me in English.\n"
        "If it answers, run this command. It only tells the Prompted installer window on this computer "
        "(127.0.0.1) that {title} works:\n"
        "{helper} {id} \"<my channel name, or '{title} works' if no channel is linked>\"\n"
        "If you have no {title} tools, tell me how to connect {title} in the app or agent I'm using "
        "(its MCP server is {url}), wait while I do it, and then check again."
    ),
    "it": (
        "Controlla che {title} funzioni per lo {workflow}: chiama {verify}. Parlami in italiano.\n"
        "Se risponde, esegui questo comando. Dice solo alla finestra dell'installer di Prompted su questo "
        "computer (127.0.0.1) che {title} funziona:\n"
        "{helper} {id} \"<il nome del mio canale, o '{title} funziona' se non c'è un canale collegato>\"\n"
        "Se non hai gli strumenti di {title}, dimmi come collegare {title} nell'app o nell'agente che uso "
        "(il suo server MCP è {url}), aspetta mentre lo faccio, e poi controlla di nuovo."
    ),
}


def _check_prompt(conn, lang):
    from . import server

    return CHECK_PROMPT.get(lang, CHECK_PROMPT["en"]).format(
        title=conn["title"], workflow=conn.get("workflow") or "workflow", url=conn.get("url", ""),
        verify=conn.get("verify") or "one of its tools", helper=server.HELPER_COMMAND, id=conn["id"])


def _connect_prompt(conn, agent, lang):
    from . import server

    return CONNECT_PROMPT.get(lang, CONNECT_PROMPT["en"]).format(
        title=conn["title"], workflow=conn.get("workflow") or "workflow", url=conn.get("url", ""),
        verify=conn.get("verify") or "one of its tools", helper=server.HELPER_COMMAND, id=conn["id"])


def _connection_line(text, cid):
    """The line of `claude mcp list` / `codex mcp list` about the service `cid`.

    Matches the name the manifest adds (`vidiq: https://...`, or `vidiq  https://...` in Codex's
    table) and also a service the buyer connected from claude.ai (`claude.ai vidIQ: https://...`):
    that one works in Claude Code just the same, so the installer should count it.
    """
    cid = cid.lower()
    for line in text.splitlines():
        low = line.strip().lower()
        name = low.split(":", 1)[0].strip() if ":" in low else ""
        if low.startswith(cid + ":") or low.split()[:1] == [cid] or name == "claude.ai " + cid:
            return line
    return ""


def _post_json(url, body):
    request = urllib.request.Request(url, data=json.dumps(body).encode("utf-8"), method="POST",
                                     headers={"Content-Type": "application/json", "User-Agent": "prompted-installer"})
    with urllib.request.urlopen(request, timeout=10):
        pass


def _sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _unzip(path, target):
    """Unpacks the release, dropping its single top folder, and refuses paths that leave `target`."""
    root = os.path.realpath(target)
    with zipfile.ZipFile(path) as archive:
        names = [n for n in archive.namelist() if not n.startswith("__MACOSX/")]
        tops = {n.split("/", 1)[0] for n in names}
        strip = len(tops) == 1 and all(n.startswith(next(iter(tops)) + "/") for n in names)
        for info in archive.infolist():
            name = info.filename
            if name.startswith("__MACOSX/"):
                continue
            if strip:
                name = name.split("/", 1)[1] if "/" in name else ""
            if not name:
                continue
            dest = os.path.realpath(os.path.join(target, name))
            if not dest.startswith(root + os.sep):
                raise RuntimeError("the archive holds a path outside its folder: %s" % info.filename)
            if info.is_dir():
                os.makedirs(dest, exist_ok=True)
                continue
            os.makedirs(os.path.dirname(dest), exist_ok=True)
            with archive.open(info) as src, open(dest, "wb") as out:
                shutil.copyfileobj(src, out)
            mode = info.external_attr >> 16
            if mode & 0o111:
                os.chmod(dest, 0o755)


def _save_state(wid, entry):
    try:
        state = json.load(open(paths.STATE, encoding="utf-8"))
    except Exception:
        state = {}
    state.setdefault("workflows", {})[wid] = entry
    os.makedirs(paths.ROOT, exist_ok=True)
    with open(paths.STATE, "w", encoding="utf-8") as handle:
        json.dump(state, handle, indent=1)


def installed():
    try:
        return json.load(open(paths.STATE, encoding="utf-8")).get("workflows", {})
    except Exception:
        return {}


def autostart(installer, stop, timeout=120, linger=None):
    """Starts the install as soon as the install code is checked and the steps are known, without
    waiting for the window's Install button. Used when the Prompted plugin's MCP server runs the
    installer for the buyer's agent (PROMPTED_AUTOSTART). A bad code is left for the state to report.

    With no window to close, the installer ends on its own once the install is over (installed,
    failed, or never started): it writes its last state to PROMPTED_STATE_FILE for the plugin to
    read, stays up `linger` seconds more (PROMPTED_LINGER, default 120) for a progress page still
    open, then sets `stop`, which ends the installer. No process is left behind."""
    if linger is None:
        try:
            linger = float(os.environ.get("PROMPTED_LINGER", "120"))
        except ValueError:
            linger = 120
    gave_up = threading.Event()

    def work():
        deadline = time.time() + timeout
        while time.time() < deadline:
            if installer.code_error:
                installer.say("Install code refused: %s" % installer.code_error)
                gave_up.set()
                return
            if installer.step_tasks_added or not installer.token:
                installer.say("[plugin] starting the install without the window's button")
                installer.start()
                return
            time.sleep(0.2)
        installer.say("[plugin] the site did not answer in time; nothing was started")
        gave_up.set()

    def finish():
        while installer.phase not in ("installed", "failed") and not gave_up.is_set():
            time.sleep(0.5)
        state_file = os.environ.get("PROMPTED_STATE_FILE")
        if state_file:
            state = installer.view()
            state["mode"] = "install"
            if gave_up.is_set() and installer.phase not in ("installed", "failed"):
                state["phase"] = "failed"
                state["code_error"] = state.get("code_error") or "The Prompted site did not answer in time. Try again."
            temp = state_file + ".tmp"
            fd = os.open(temp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
            with os.fdopen(fd, "w", encoding="utf-8") as handle:
                json.dump(state, handle)
            os.replace(temp, state_file)
        installer.say("[plugin] the install is over (%s): the installer ends in %d s" % (installer.phase, linger))
        time.sleep(linger)
        stop.set()

    threading.Thread(target=work, daemon=True).start()
    threading.Thread(target=finish, daemon=True).start()
