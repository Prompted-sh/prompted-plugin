"use strict";
/* The installer window. It reads the installer's state from the local server and draws one step
   at a time, like a stepper: dots on top, Back / Skip / Continue below. Everything on screen is
   updated in place, never rebuilt, so motion always continues from where it is. */

const KEY = location.hash.slice(1);
const $ = (s, root = document) => root.querySelector(s);
const esc = (v) => String(v ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);

const T = {
  en: {
    back: "Back", next: "Continue", skip: "Skip", install: "Install", retry: "Try again", finish: "Finish", close: "Close",
    welcomeLabel: "Workflow installer",
    welcomeTitle: (n) => (n ? `Set up ${n}` : "Set up your workflow"),
    welcomeLead: "Everything the workflow needs, installed in its own folder and checked before you start. Your agent gets the skills, your computer keeps its own setup.",
    factSize: "Download", factTime: "Takes about", factWhere: "Installs", factWhereV: "Only for you, no admin",
    minutes: "5 minutes",
    checkLabel: "Step 1", checkTitle: "Your computer",
    checkLead: "A quick look before anything is downloaded.",
    sysOs: "System", sysSpace: "Free space", sysAgent: "AI agent", sysCode: "Install code",
    unsupported: "This workflow runs on macOS, Windows (64-bit) and Linux (64-bit).",
    spaceLow: (gb) => `${gb} GB free. Make room for the tools before you install.`,
    spaceOk: (gb) => `${gb} GB free`,
    noAgent: "No agent found. Install Claude Code or Codex first, or continue and add the skills later.",
    installLabel: "Step 2", installTitle: "Installing",
    installLead: "Each step is shown as it runs. You can open the details to see every line.",
    working: "Working on it", allDone: "Everything is installed", failed: "Something went wrong",
    stepOf: (n, total) => `Step ${n} of ${total}`,
    allDoneDetail: "Everything the workflow needs is in place.",
    details: "Show every line", openLog: "Open the log file",
    connectLabel: "Step 3", connectTitle: "Your accounts",
    connectLead: (first) => `Connect them now, or skip: when you start the workflow with “${first}”, your agent checks them and walks you through it.`,
    doneIssues: (what) => `The final check found something to fix: ${what}. The workflow is installed; open the Prompted app later to check again.`,
    needs: (n) => `You need ${n}.`,
    appTitle: (s, a) => `Connect ${s} in ${a}`,
    appDetail: (a) => `Opens a chat in ${a} with the steps ready. ${a} connects it with you, checks that it works, and this window updates by itself.`,
    appButton: (a) => `Connect in ${a}`, appAgain: (a) => `Open ${a} again`,
    appWaiting: (a) => `Waiting for ${a}: send the message there and follow its steps. You can also skip and do it later.`,
    appPageDetail: (s, a) => `Opens ${s} in ${a}: click Connect there and sign in. Then come back here.`,
    appOpened: (s, a) => `Connected ${s} in ${a}?`,
    appOpenedDetail: (s, a) => `On the ${s} page, click Connect and sign in. Then let ${a} check it, or just continue: your agent checks it again when you start the workflow.`,
    appPageAgain: (s) => `Open the ${s} page`, appVerify: (a) => `Check it with ${a}`,
    appChecking: (s, a) => `${a} is checking ${s}`,
    appCheckingDetail: (a) => `Send the message in ${a}. This window updates by itself, and you can continue at any time.`,
    appDone: (s) => `${s} is connected`,
    appDoneDetail: (a, d) => (d ? `${a} checked it: ${d}.` : `${a} checked it.`),
    appDoneManual: "You said it works. Your agent checks it again the first time you start the workflow.",
    copyMessage: "Copy the message", itWorks: "It works, continue",
    reportLabel: "Send Prompted an install report",
    reportDetail: "Which steps worked and how long they took, your system and which AI apps were found. Nothing else from your computer. It helps us fix installs.",
    addTitle: (s, a) => `Add ${s} to ${a}`,
    addDetail: (s, a) => `Saves ${s} in ${a}'s settings, for every folder. Nothing is sent to ${s} at this point.`,
    addButton: (a) => `Add to ${a}`,
    signTitle: (s) => `Sign in to ${s}`, youDoThis: "You do this",
    checkAgain: "Check again", added: "Added", signedIn: "Signed in", notSigned: "Not signed in yet",
    noAgentFor: (s) => `The installer could not reach your agent to add ${s}.`,
    noAgentDetail: (s) => `Skip this step: when you start the workflow in your agent, it checks ${s} and walks you through connecting it.`,
    healthLabel: "Step 4", healthTitle: "Health check",
    healthLead: "The workflow's own check, run inside the new setup.",
    checking: "Checking…", checkingItem: "Checking",
    doneLabel: "Ready", doneTitle: "You're set up",
    doneLead: "Open Claude (or restart it) so it finds the new skills, then start a Code session with:",
    openClaude: "Open Claude", openClaudeCode: "Open Claude Code",
    copy: "Copy", copied: "Copied",
    openAgent: (a) => `Open ${a}`,
    doneApp: "Finish adds a Prompted app to your computer: open it any time to check your setup.",
    whereTitle: "Where things go", whereTools: "Tools and workflow", whereSkills: "Skills", whereWork: "Your files", whereWorkV: "never touched",
    emptyTitle: "Nothing installed yet",
    emptyLead: "Install a workflow with the command on its library page at prompted.sh.",
    tasks: {
      download: ["Download the workflow", "Fetches this release and checks its SHA-256."],
      runtime: ["Install the tools", "Everything the workflow runs on, in its own folder. Nothing system-wide."],
      agents: ["Add the skills to your agent", "Copies the skills into every AI agent found on this computer."],
      motion: ["Motion graphics engine", "Installs the packages the motion graphics render with."],
      link: ["Make it findable", "Puts the commands where your agent looks for them."],
      check: ["Check the setup", "Starts each new tool and checks it. macOS looks at new programs the first time they run, so this can take a minute, once."],
    },
  },
  it: {
    back: "Indietro", next: "Continua", skip: "Salta", install: "Installa", retry: "Riprova", finish: "Fine", close: "Chiudi",
    welcomeLabel: "Installazione del workflow",
    welcomeTitle: (n) => (n ? `Configura ${n}` : "Configura il tuo workflow"),
    welcomeLead: "Tutto ciò che serve al workflow, installato in una cartella a parte e verificato prima di iniziare. Il tuo agente riceve le skill, il tuo computer resta com'è.",
    factSize: "Download", factTime: "Tempo", factWhere: "Installa", factWhereV: "Solo per te, senza admin",
    minutes: "circa 5 minuti",
    checkLabel: "Passo 1", checkTitle: "Il tuo computer",
    checkLead: "Un controllo veloce prima di scaricare qualsiasi cosa.",
    sysOs: "Sistema", sysSpace: "Spazio libero", sysAgent: "Agente AI", sysCode: "Codice di installazione",
    unsupported: "Questo workflow funziona su macOS, Windows (64 bit) e Linux (64 bit).",
    spaceLow: (gb) => `${gb} GB liberi. Fai spazio per gli strumenti prima di installare.`,
    spaceOk: (gb) => `${gb} GB liberi`,
    noAgent: "Nessun agente trovato. Installa prima Claude Code o Codex, oppure continua e aggiungi le skill dopo.",
    installLabel: "Passo 2", installTitle: "Installazione",
    installLead: "Ogni passaggio compare mentre viene eseguito. Apri i dettagli per vedere ogni riga.",
    working: "Al lavoro", allDone: "Tutto installato", failed: "Qualcosa è andato storto",
    stepOf: (n, total) => `Passo ${n} di ${total}`,
    allDoneDetail: "Tutto quello che serve al workflow è al suo posto.",
    details: "Mostra ogni riga", openLog: "Apri il file di log",
    connectLabel: "Passo 3", connectTitle: "I tuoi account",
    connectLead: (first) => `Collegali ora, oppure salta: quando avvii il workflow con “${first}”, il tuo agente li controlla e ti guida.`,
    doneIssues: (what) => `Il controllo finale ha trovato qualcosa da sistemare: ${what}. Il workflow è installato; apri l'app Prompted più tardi per ricontrollare.`,
    needs: (n) => `Ti serve ${n.replace(/^a /, "un ")}.`,
    appTitle: (s, a) => `Collega ${s} in ${a}`,
    appDetail: (a) => `Apre una chat in ${a} con i passaggi pronti. ${a} lo collega insieme a te, controlla che funzioni e questa finestra si aggiorna da sola.`,
    appButton: (a) => `Collega in ${a}`, appAgain: (a) => `Riapri ${a}`,
    appWaiting: (a) => `In attesa di ${a}: invia il messaggio lì e segui i suoi passaggi. Puoi anche saltare e farlo dopo.`,
    appPageDetail: (s, a) => `Apre ${s} in ${a}: clicca Connetti e accedi. Poi torna qui.`,
    appOpened: (s, a) => `Hai collegato ${s} in ${a}?`,
    appOpenedDetail: (s, a) => `Nella pagina di ${s}, clicca Connetti e accedi. Poi fallo controllare a ${a}, o continua e basta: il tuo agente lo ricontrolla quando avvii il workflow.`,
    appPageAgain: (s) => `Apri la pagina di ${s}`, appVerify: (a) => `Fallo controllare a ${a}`,
    appChecking: (s, a) => `${a} sta controllando ${s}`,
    appCheckingDetail: (a) => `Invia il messaggio in ${a}. Questa finestra si aggiorna da sola, e puoi continuare quando vuoi.`,
    appDone: (s) => `${s} è collegato`,
    appDoneDetail: (a, d) => (d ? `${a} l'ha controllato: ${d}.` : `${a} l'ha controllato.`),
    appDoneManual: "Hai detto che funziona. Il tuo agente lo ricontrolla la prima volta che avvii il workflow.",
    copyMessage: "Copia il messaggio", itWorks: "Funziona, continua",
    reportLabel: "Invia a Prompted un resoconto dell'installazione",
    reportDetail: "Quali passaggi sono riusciti e quanto ci hanno messo, il tuo sistema e quali app di AI ha trovato. Nient'altro dal tuo computer. Ci aiuta a sistemare le installazioni.",
    addTitle: (s, a) => `Aggiungi ${s} a ${a}`,
    addDetail: (s, a) => `Salva ${s} nelle impostazioni di ${a}, per ogni cartella. Per ora a ${s} non viene inviato nulla.`,
    addButton: (a) => `Aggiungi a ${a}`,
    signTitle: (s) => `Accedi a ${s}`, youDoThis: "Lo fai tu",
    checkAgain: "Ricontrolla", added: "Aggiunto", signedIn: "Accesso fatto", notSigned: "Accesso non ancora fatto",
    noAgentFor: (s) => `L'installer non è riuscito a raggiungere il tuo agente per aggiungere ${s}.`,
    noAgentDetail: (s) => `Salta questo passo: quando avvii il workflow nel tuo agente, controlla ${s} e ti guida nel collegarlo.`,
    healthLabel: "Passo 4", healthTitle: "Controllo finale",
    healthLead: "Il controllo del workflow, eseguito nella nuova installazione.",
    checking: "Controllo in corso…", checkingItem: "Controllo",
    doneLabel: "Pronto", doneTitle: "È tutto pronto",
    doneLead: "Apri Claude (o riavvialo) così trova le nuove skill, poi avvia una sessione Code con:",
    openClaude: "Apri Claude", openClaudeCode: "Apri Claude Code",
    copy: "Copia", copied: "Copiato",
    openAgent: (a) => `Apri ${a}`,
    doneApp: "Fine aggiunge l’app Prompted al tuo computer: aprila quando vuoi per controllare la configurazione.",
    whereTitle: "Dove va ogni cosa", whereTools: "Strumenti e workflow", whereSkills: "Skill", whereWork: "I tuoi file", whereWorkV: "mai toccati",
    emptyTitle: "Ancora nessuna installazione",
    emptyLead: "Installa un workflow con il comando nella sua pagina della libreria su prompted.sh.",
    tasks: {
      download: ["Scarica il workflow", "Scarica questa versione e ne verifica lo SHA-256."],
      runtime: ["Installa gli strumenti", "Tutto ciò su cui gira il workflow, in una cartella a parte. Niente di globale."],
      agents: ["Aggiungi le skill al tuo agente", "Copia le skill in ogni agente AI trovato su questo computer."],
      motion: ["Motore delle grafiche animate", "Installa i pacchetti con cui vengono renderizzate le grafiche."],
      link: ["Rendilo raggiungibile", "Mette i comandi dove il tuo agente li cerca."],
      check: ["Controlla l'installazione", "Avvia ogni nuovo strumento e lo controlla. macOS esamina i nuovi programmi al primo avvio, quindi può volerci un minuto, una volta sola."],
    },
  },
};
/* ------------------------------------------------ motion
   One spring for everything that moves: critically damped (no overshoot), response 0.4 s, the
   default Apple ships for repositioning. CSS reads it as a linear() curve; Web Animations too. */
const SPRING_MS = 600;
const SPRING = (() => {
  const omega = (2 * Math.PI) / 0.4;
  const seconds = SPRING_MS / 1000;
  const points = [];
  for (let i = 0; i <= 40; i++) {
    const s = (i / 40) * seconds;
    points.push((1 - (1 + omega * s) * Math.exp(-omega * s)).toFixed(4));
  }
  points[points.length - 1] = "1";
  return `linear(${points.join(", ")})`;
})();
document.documentElement.style.setProperty("--spring", SPRING);
const reduce = matchMedia("(prefers-reduced-motion: reduce)");

/** The quicker spring for swapping one line of activity for the next (response 0.26 s). */
const SWAP_MS = 380;
const SWAP = (() => {
  const omega = (2 * Math.PI) / 0.26;
  const points = [];
  for (let i = 0; i <= 30; i++) {
    const s = (i / 30) * (SWAP_MS / 1000);
    points.push((1 - (1 + omega * s) * Math.exp(-omega * s)).toFixed(4));
  }
  points[points.length - 1] = "1";
  return `linear(${points.join(", ")})`;
})();

/**
 * Element.animate with a backstop: if the page's animation clock stalls (WebKit can stop it while
 * macOS rebuilds the window around the page), the animation is finished on a plain timer so
 * nothing is left stuck at its first frame, invisible.
 */
function play(el, frames, options) {
  const animation = el.animate(frames, options);
  setTimeout(() => {
    if (animation.playState === "running" || animation.playState === "paused") animation.finish();
  }, options.duration + 250);
  return animation;
}

/**
 * One slot that always shows the latest item: when the key changes, the old content slides up and
 * fades while the new one rises in from below, both on the same spring. Same key: updated in place.
 */
function swapSlot(slot, key, make) {
  const current = slot.lastElementChild;
  if (current && current.dataset.key === key) return current;
  const holder = document.createElement("template");
  holder.innerHTML = make().trim();
  const next = holder.content.firstElementChild;
  next.dataset.key = key;
  slot.append(next);
  if (current) {
    current.classList.add("leaving");
    const out = reduce.matches
      ? play(current, [{ opacity: 1 }, { opacity: 0 }], { duration: 150, fill: "forwards" })
      : play(current, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-18px)" }], { duration: SWAP_MS, easing: SWAP, fill: "forwards" });
    out.finished.then(() => current.remove(), () => current.remove());
    if (reduce.matches) play(next, [{ opacity: 0 }, { opacity: 1 }], { duration: 150 });
    else play(next, [{ opacity: 0, transform: "translateY(18px)" }, { opacity: 1, transform: "none" }], { duration: SWAP_MS, easing: SWAP });
  }
  return next;
}

/** Slides something in from the side it comes from, starting from wherever it is now. */
function enter(el, from = { x: 0, y: 10 }) {
  if (!el.animate) return;
  if (reduce.matches) {
    play(el, [{ opacity: 0 }, { opacity: 1 }], { duration: 180, easing: "ease-out" });
    return;
  }
  play(
    el,
    [{ opacity: 0, transform: `translate(${from.x}px, ${from.y}px)` }, { opacity: 1, transform: "none" }],
    { duration: SPRING_MS, easing: SPRING },
  );
}

/* ------------------------------------------------ status marks
   One element per row for its whole life: the ring spins while it runs, then a filled disc grows
   in under it and the check draws itself. Never rebuilt, so the spin never jumps. */
const MARK = `<span class="mark" data-s="wait"><i class="ring"></i><i class="disc"></i>
  <svg class="i-check" viewBox="0 0 12 12" aria-hidden="true"><path d="M2.5 6.2l2.3 2.3 4.7-5"/></svg>
  <svg class="i-cross" viewBox="0 0 12 12" aria-hidden="true"><path d="M3.5 3.5l5 5M8.5 3.5l-5 5"/></svg>
  <svg class="i-bang" viewBox="0 0 12 12" aria-hidden="true"><path d="M6 2.8v3.8M6 9.2v.1"/></svg></span>`;
const ARROW = '<svg class="arrow" viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8h10M9 4l4 4-4 4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const COPY_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2.5"/><path d="M16 8V6.5A2.5 2.5 0 0 0 13.5 4h-7A2.5 2.5 0 0 0 4 6.5v7A2.5 2.5 0 0 0 6.5 16H8"/></svg>';
const TICK_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12l5 5 9-10"/></svg>';
const STATUS = { ok: "done", done: "done", run: "run", fail: "fail", missing: "fail", warn: "warn", wait: "wait" };

function setMark(markEl, status) {
  const s = STATUS[status] || "wait";
  if (markEl.dataset.s !== s) markEl.dataset.s = s;
}
function setText(el, value) {
  const text = value ?? "";
  if (el && el.textContent !== text) el.textContent = text;
}

/**
 * Keeps a list's rows in step with `items` (each with an id): rows are made once, updated in
 * place, and new ones slide in. `make` returns the row's HTML, `update(row, item, index)` fills it.
 */
function syncList(list, items, make, update) {
  const existing = new Map([...list.children].map((el) => [el.dataset.id, el]));
  items.forEach((item, index) => {
    let row = existing.get(item.id);
    if (!row) {
      const holder = document.createElement("template");
      holder.innerHTML = make(item).trim();
      row = holder.content.firstElementChild;
      row.dataset.id = item.id;
      list.insertBefore(row, list.children[index] || null);
      if (list.dataset.ready) enter(row);
    } else if (list.children[index] !== row) {
      list.insertBefore(row, list.children[index] || null);
    }
    existing.delete(item.id);
    update(row, item, index);
  });
  existing.forEach((row) => row.remove());
  list.dataset.ready = "1";
}

const ROW = `<li class="row">${MARK}<div class="txt"><div class="title"></div><div class="detail"></div>
  <div class="line"></div><div class="bar"><span></span></div><div class="error"></div></div><span class="time"></span></li>`;

function fillRow(row, { status, title, detail, line, progress, error, time }) {
  if (row.dataset.s !== status) row.dataset.s = status;
  setMark(row.querySelector(".mark"), status);
  setText(row.querySelector(".title"), title);
  setText(row.querySelector(".detail"), detail);
  setText(row.querySelector(".line"), line);
  setText(row.querySelector(".error"), error);
  setText(row.querySelector(".time"), time);
  const bar = row.querySelector(".bar");
  bar.classList.toggle("busy", progress == null);
  bar.firstElementChild.style.width = progress == null ? "" : `${Math.round(progress * 100)}%`;
}

/* ------------------------------------------------ state */
let state = null;
let t = T.en;
let screens = [];
let at = 0;
let drawn = null;
let revealed = 0; // how many health check results are shown so far
let revealTimer = null;

async function api(path, body) {
  const response = await fetch(path, {
    method: body === undefined ? "GET" : "POST",
    headers: { "X-Prompted-Key": KEY, "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  return response.json();
}

function taskText(task) {
  const known = t.tasks[task.id];
  return known ? { title: known[0], detail: known[1] } : { title: task.title, detail: task.detail };
}

// The workflow's film. A manifest with `animation: none` gets a window without one.
const noFilm = () => Boolean(state && state.animation === "none");
const film = (hash, cls = "") =>
  noFilm() ? "" : `<div class="hero ${cls}"><iframe src="flow.html${hash}" title="" tabindex="-1"></iframe></div>`;

function firstRun() {
  const agent = state.system.agents.find((a) => a.command) || state.system.agents[0];
  return (state.first_run && (state.first_run[agent && agent.id] || state.first_run.other)) || "/yt-setup";
}

function claudeAction() {
  const s = state.system;
  // The app opens a new session with the first command typed in, ready to send.
  if (s.claude_app) return { label: t.openClaude, path: "/api/claude", body: { prompt: firstRun() } };
  const claude = s.agents.find((a) => a.id === "claude" && a.command);
  if (claude) return { label: t.openClaudeCode, path: "/api/claude", body: { prompt: firstRun() } };
  const codex = s.agents.find((a) => a.id === "codex" && a.command);
  if (codex) return { label: t.openAgent("Codex"), path: "/api/terminal", body: { command: "codex" } };
  return null;
}

/* ------------------------------------------------ the screens */
const SCREENS = {
  welcome: {
    fixed: true,
    draw() {
      return `${film("#band")}<div class="body">
        <div class="head"><p class="label">${t.welcomeLabel}</p>
        <h1 id="welcome-title"></h1><p class="lead">${t.welcomeLead}</p></div>
        <dl class="facts">
          <div><dt>${t.factSize}</dt><dd id="fact-size"></dd></div>
          <div><dt>${t.factTime}</dt><dd>${t.minutes}</dd></div>
          <div><dt>${t.factWhere}</dt><dd>${t.factWhereV}</dd></div>
        </dl></div>`;
    },
    live() {
      const w = state.workflow;
      setText($("#welcome-title"), t.welcomeTitle(w.name));
      setText($("#fact-size"), w.download_mb ? `~${w.download_mb} MB` : "~1 GB");
    },
    next: () => ({ label: t.next, ok: true }),
  },

  check: {
    draw: () => `<div class="body"><div class="head"><p class="label">${t.checkLabel}</p><h1>${t.checkTitle}</h1><p class="lead">${t.checkLead}</p></div>
      <ul class="rows" id="rows"></ul>
      <div class="card"><h2>${t.whereTitle}</h2><dl class="where">
        <dt>${t.whereTools}</dt><dd>~/.prompted</dd><dt>${t.whereSkills}</dt><dd>${state.system.agents.map((a) => "~/." + a.id + "/skills").join(", ") || "-"}</dd>
        <dt>${t.whereWork}</dt><dd class="plain">${t.whereWorkV}</dd></dl></div>
      <label class="report-opt"><input type="checkbox" id="report" checked><span><strong>${t.reportLabel}</strong><br><span class="muted">${t.reportDetail}</span></span></label></div>`,
    live() {
      const s = state.system;
      const spaceOk = s.free_gb >= 5;
      const agents = s.agents.map((a) => a.label).join(", ");
      const items = [
        { id: "os", status: s.supported ? "ok" : "fail", title: t.sysOs, detail: s.supported ? s.os : `${s.os}. ${t.unsupported}` },
        { id: "space", status: spaceOk ? "ok" : "warn", title: t.sysSpace, detail: spaceOk ? t.spaceOk(s.free_gb) : t.spaceLow(s.free_gb) },
        { id: "agent", status: agents ? "ok" : "warn", title: t.sysAgent, detail: agents || t.noAgent },
        ...(state.code_error ? [{ id: "code", status: "fail", title: t.sysCode, detail: state.code_error }] : []),
      ];
      syncList($("#rows"), items, () => ROW, (row, item) => fillRow(row, item));
    },
    next: () => ({ label: t.install, ok: state.system.supported && !state.code_error }),
    go: () => api("/api/install", { report: $("#report") ? $("#report").checked : true }),
  },

  install: {
    fixed: true,
    // The film is spread over the install's steps: each finished step plays the same share of it.
    draw: () => `${film("#band,steps", "band")}
      <div class="body"><div class="head"><p class="label">${t.installLabel}</p><h1>${t.installTitle}</h1></div>
      <div class="slot" id="slot"></div>
      <div class="progress"><ol class="segments" id="segments"></ol><span class="count" id="count"></span></div>
      <div><button class="pill small" id="openlog" hidden>${t.openLog}</button></div></div>`,
    live() {
      const tasks = state.tasks;
      const failed = state.phase === "failed";
      const finished = state.phase === "installed";
      const current = tasks.find((x) => x.status === "run" || x.status === "fail") || (finished ? null : tasks.find((x) => x.status === "wait"));
      const key = finished ? "done" : current ? `${current.id}:${current.status === "fail" ? "fail" : "on"}` : "start";
      const card = swapSlot($("#slot"), key, () => `<div class="now-card">${MARK}<div class="txt"><div class="title"></div><div class="detail"></div><div class="line"></div><div class="error"></div></div><span class="time"></span></div>`);
      const text = current ? taskText(current) : { title: t.allDone, detail: "" };
      const status = finished ? "done" : failed ? "fail" : "run";
      card.dataset.s = status;
      setMark(card.querySelector(".mark"), status);
      setText(card.querySelector(".title"), finished ? t.allDone : failed ? `${t.failed}: ${text.title}` : text.title);
      setText(card.querySelector(".detail"), finished ? t.allDoneDetail : text.detail);
      setText(card.querySelector(".line"), current && current.status === "run" ? current.line : "");
      setText(card.querySelector(".error"), current && current.error ? current.error : "");
      setText(card.querySelector(".time"), current && current.seconds != null ? `${current.seconds}s` : "");
      // The whole install at a glance: one segment per step.
      const segments = $("#segments");
      while (segments.children.length < tasks.length) segments.append(document.createElement("li"));
      while (segments.children.length > tasks.length) segments.lastElementChild.remove();
      tasks.forEach((task, i) => {
        const seg = segments.children[i];
        if (seg.dataset.s !== task.status) seg.dataset.s = task.status;
      });
      const done = tasks.filter((x) => x.status === "done").length;
      setText($("#count"), t.stepOf(Math.min(done + (finished ? 0 : 1), tasks.length), tasks.length));
      // Sent on every poll, so a film that is still loading catches up on the next one.
      const frame = $("#screen .hero iframe");
      if (frame && frame.contentWindow) frame.contentWindow.postMessage({ prompted: "progress", done, total: tasks.length, failed }, "*");
      // Every line still goes to the log file; it is offered only when something fails.
      $("#openlog").hidden = !failed;
    },
    next: () => (state.phase === "failed" ? { label: t.retry, ok: true, retry: true } : { label: t.next, ok: state.phase === "installed" }),
    go: () => (state.phase === "failed" ? api("/api/install", {}).then(() => false) : true),
    noBack: true,
  },

  connect: {
    // The install already asked the agent; only ask here if that answer is missing.
    enter: () => {
      if (state.connections.some((c) => c.added == null && !c.busy)) api("/api/connect/check", {});
    },
    draw: () => `<div class="body"><div class="head"><p class="label">${t.connectLabel}</p><h1>${t.connectTitle}</h1><p class="lead">${t.connectLead(firstRun())}</p></div><div class="rows" id="cards"></div></div>`,
    live() {
      const names = { claude: "Claude Code", codex: "Codex" };
      syncList($("#cards"), state.connections,
        () => `<section class="card connection"><div class="conn-head"><h2></h2><p class="detail"></p></div>
          <ol class="rows steps">
            <li class="row step-app" hidden>${MARK}<div class="txt"><div class="title"></div><div class="detail"></div><div class="buttons under"></div></div><span class="act"></span></li>
            <li class="row step-add">${MARK}<div class="txt"><div class="title"></div><div class="detail"></div><div class="error"></div></div><span class="act"></span></li>
            <li class="row step-sign">${MARK}<div class="txt"><div class="title"><span class="t"></span> <span class="tag"></span></div><div class="detail"></div>
              <div class="command small-cmd"><code class="selectable"></code><span class="buttons"></span></div></div><span class="act"></span></li>
          </ol></section>`,
        (card, c) => {
          const agent = names[c.agent] || c.agent;
          setText(card.querySelector("h2"), c.title);
          setText(card.querySelector(".conn-head .detail"), [c.detail, c.needs ? t.needs(c.needs) : ""].filter(Boolean).join(" "));
          const add = card.querySelector(".step-add");
          const sign = card.querySelector(".step-sign");
          const viaApp = card.querySelector(".step-app");
          viaApp.hidden = !c.app;
          if (c.app) {
            // The agent's app does the connecting: the installer opens a chat in it with the steps, the
            // agent checks the service by using it and then tells this window, which comes back in front.
            add.hidden = sign.hidden = true;
            const app = { claude: "Claude", codex: "Codex" }[c.app] || c.app;
            // Connect (the service's page in the app) > optional check by the agent > checked.
            const s = c.confirmed ? "done" : c.waiting ? "run" : "wait";
            if (viaApp.dataset.s !== s) viaApp.dataset.s = s;
            setMark(viaApp.querySelector(".mark"), s);
            const id = esc(c.id);
            let title, detail, act, under = "";
            if (c.confirmed) {
              title = t.appDone(c.title);
              detail = c.manual ? t.appDoneManual : t.appDoneDetail(app, c.confirmed_detail);
              act = `<span class="muted">${t.signedIn}</span>`;
            } else if (c.waiting) {
              title = c.page ? t.appChecking(c.title, app) : t.appTitle(c.title, app);
              detail = c.page ? t.appCheckingDetail(app) : t.appWaiting(app);
              act = `<button class="pill small" data-${c.page ? "verify" : "app"}="${id}">${esc(t.appAgain(app))}</button>`;
              // Never stuck on the app: the same message to paste by hand, and a way on without its answer.
              under = `${c.prompt ? `<button class="pill small" id="copy" data-value="${esc(c.prompt)}">${esc(t.copyMessage)}</button>` : ""}
                <button class="pill small" data-manual="${id}">${esc(t.itWorks)}</button>`;
            } else if (c.opened) {
              title = t.appOpened(c.title, app);
              detail = t.appOpenedDetail(c.title, app);
              // Two buttons do not fit beside the text: they go under it.
              act = "";
              under = `<button class="pill dark" data-verify="${id}">${esc(t.appVerify(app))}</button>
                <button class="pill small" data-app="${id}">${esc(t.appPageAgain(c.title))}</button>`;
            } else {
              title = t.appTitle(c.title, app);
              detail = c.page ? t.appPageDetail(c.title, app) : t.appDetail(app);
              act = `<button class="pill dark" data-app="${id}">${esc(t.appButton(app))}</button>`;
            }
            setText(viaApp.querySelector(".title"), title);
            setText(viaApp.querySelector(".detail"), detail);
            const below = viaApp.querySelector(".under");
            below.hidden = !under;
            if (below.dataset.html !== under) { below.innerHTML = under; below.dataset.html = under; }
            const box = viaApp.querySelector(".act");
            if (box.dataset.html !== act) { box.innerHTML = act; box.dataset.html = act; }
            return;
          }
          if (!c.agent) {
            // These rows are not task rows: fillRow() looks for a progress bar they don't have. It used
            // to throw here on every poll, so the buttons were never drawn again and the buyer could
            // neither continue nor skip.
            add.hidden = false;
            sign.hidden = true;
            setMark(add.querySelector(".mark"), "warn");
            setText(add.querySelector(".title"), t.noAgentFor(c.title));
            setText(add.querySelector(".detail"), t.noAgentDetail(c.title));
            setText(add.querySelector(".error"), "");
            const addBox = add.querySelector(".act");
            if (addBox.dataset.html) { addBox.innerHTML = ""; addBox.dataset.html = ""; }
            return;
          }
          const checking = c.busy && c.added == null;
          setMark(add.querySelector(".mark"), c.added ? "done" : c.busy ? "run" : "wait");
          setText(add.querySelector(".title"), t.addTitle(c.title, agent));
          setText(add.querySelector(".detail"), t.addDetail(c.title, agent));
          setText(add.querySelector(".error"), c.error || "");
          const addAct = c.added ? `<span class="muted">${t.added}</span>`
            : `<button class="pill dark" data-add="${esc(c.id)}" ${c.busy ? "disabled" : ""}>${esc(t.addButton(agent))}</button>`;
          const addBox = add.querySelector(".act");
          if (addBox.dataset.html !== addAct) { addBox.innerHTML = addAct; addBox.dataset.html = addAct; }

          setMark(sign.querySelector(".mark"), c.signed_in ? "done" : checking ? "run" : "wait");
          sign.classList.toggle("muted-row", !c.added);
          setText(sign.querySelector(".t"), t.signTitle(c.title));
          setText(sign.querySelector(".tag"), t.youDoThis);
          setText(sign.querySelector(".detail"), c.sign_in || "");
          setText(sign.querySelector("code"), c.sign_in_command || "");
          // The same button as on the last step: the Claude app when it is there.
          const open = c.agent === "claude"
            ? `<button class="pill dark" id="agent" ${c.added ? "" : "disabled"}>${esc((claudeAction() || { label: t.openClaudeCode }).label)}</button>`
            : `<button class="pill dark" data-terminal="${esc(c.sign_in_command)}" ${c.added ? "" : "disabled"}>${esc(t.openAgent(agent))}</button>`;
          const buttons = `<button class="icon-btn" id="copy" data-value="${esc(c.sign_in_command || "")}" aria-label="${t.copy}" title="${t.copy}">${COPY_ICON}</button>${open}`;
          const signButtons = sign.querySelector(".buttons");
          if (signButtons.dataset.html !== buttons) { signButtons.innerHTML = buttons; signButtons.dataset.html = buttons; }
          const signAct = c.signed_in ? `<span class="muted">${t.signedIn}</span>`
            : c.added ? `<button class="pill small" data-recheck="1" ${c.busy ? "disabled" : ""}>${t.checkAgain}</button>` : "";
          const signBox = sign.querySelector(".act");
          if (signBox.dataset.html !== signAct) { signBox.innerHTML = signAct; signBox.dataset.html = signAct; }
        });
    },
    next: () => ({ label: t.next, ok: true }),
    skip: true,
  },

  health: {
    draw: () => `<div class="body"><div class="head"><p class="label">${state.mode === "open" ? esc(state.workflow.name) : t.healthLabel}</p><h1>${t.healthTitle}</h1><p class="lead">${t.healthLead}</p></div>
      <ul class="rows grid" id="rows"></ul></div>`,
    live() {
      const report = state.check && !state.checking ? state.check : null;
      const results = new Map(((report && report.items) || []).map((i) => [i.id, i]));
      // What will be checked is known before the check runs: list it, then let each one settle.
      const plan = state.check_plan.length ? state.check_plan : ((report && report.items) || []).map((i) => ({ id: i.id, label: i.label }));
      const items = report && report.error ? [{ id: "error", label: t.failed }] : plan;
      if (report && revealed < items.length && !revealTimer) {
        revealTimer = setInterval(() => {
          revealed += 1;
          if (revealed >= items.length) {
            clearInterval(revealTimer);
            revealTimer = null;
          }
          SCREENS.health.live();
          drawButtons();
        }, reduce.matches ? 30 : 140);
      }
      if (!report) revealed = 0;
      syncList($("#rows"), items, () => ROW, (row, item, index) => {
        const shown = report && index < revealed;
        const result = report && report.error ? { status: "fail", detail: report.error } : results.get(item.id);
        fillRow(row, {
          status: shown ? (result ? result.status : "warn") : "run",
          title: (result && result.label) || item.label,
          detail: shown ? (result ? result.detail : "") : `${t.checkingItem}…`,
          line: "",
          progress: 0,
          error: "",
          time: "",
        });
      });
    },
    // Settled once every row on screen is revealed. A check that failed outright shows one row, not
    // the planned list: counting the plan there left Continue disabled for good, so the buyer could
    // only go Back to the accounts screen and looked stuck on it.
    settled() {
      if (!state.check || state.checking) return false;
      const rows = state.check.error ? 1 : state.check_plan.length || (state.check.items || []).length;
      return revealed >= Math.max(1, rows);
    },
    next: () => ({ label: t.next, ok: SCREENS.health.settled() }),
    // The check only reports: never let it be the step the buyer cannot get past.
    get skip() {
      return state.mode === "install";
    },
  },

  done: {
    fixed: true,
    draw() {
      const agent = state.system.agents.find((a) => a.command) || state.system.agents[0];
      const first = (state.first_run && (state.first_run[agent && agent.id] || state.first_run.other)) || "/yt-setup";
      const action = claudeAction();
      return `${film("#band,end")}<div class="body">
        <div class="head"><p class="label ready">${MARK.replace('data-s="wait"', 'data-s="done"')}${t.doneLabel}</p><h1>${t.doneTitle}</h1><p class="lead">${t.doneLead}</p></div>
        <div class="command"><code class="selectable">${esc(first)}</code><span class="buttons">
          <button class="icon-btn" id="copy" data-value="${esc(first)}" aria-label="${t.copy}" title="${t.copy}">${COPY_ICON}</button>
          ${action ? `<button class="pill dark" id="agent">${esc(action.label)}</button>` : ""}</span></div>
        ${state.mode === "install" && checkIssues().length ? `<p class="note warn">${esc(t.doneIssues(checkIssues().join(", ")))} <button class="pill small" id="openlog">${t.openLog}</button></p>` : ""}
        ${state.mode === "install" ? `<p class="note">${t.doneApp}</p>` : ""}</div>`;
    },
    next: () => ({ label: state.mode === "install" ? t.finish : t.close, ok: true }),
    go: async () => {
      if (state.mode === "install") await api("/api/finish", {});
      await api("/api/close", {});
      return false;
    },
  },

  empty: {
    draw: () => `<div class="body"><div class="head"><h1>${t.emptyTitle}</h1><p class="lead">${t.emptyLead}</p></div></div>`,
    next: () => ({ label: t.close, ok: true }),
    go: () => api("/api/close", {}).then(() => false),
  },
};

/** What the install's check found wrong, as short labels; empty when all is fine. */
function checkIssues() {
  const check = state.check;
  if (!check || state.checking) return [];
  if (check.error) return [check.error];
  return (check.items || []).filter((i) => i.status !== "ok" && i.status !== "warn").map((i) => i.label || i.id);
}

function plan() {
  if (state.mode === "empty") return ["empty"];
  if (state.mode === "open") return ["health", "done"];
  // The install's last task runs the workflow's own check. It has no screen of its own here: what it
  // finds is listed on the last screen, so the accounts screen (optional) is always the last step.
  return ["welcome", "check", "install", ...(state.connections.length ? ["connect"] : []), "done"];
}

/* ------------------------------------------------ drawing */
function drawDots() {
  const list = $("#dots");
  if (screens.length < 2) {
    list.replaceChildren();
    return;
  }
  while (list.children.length < screens.length) list.append(document.createElement("li"));
  while (list.children.length > screens.length) list.lastElementChild.remove();
  [...list.children].forEach((dot, i) => {
    const s = i === at ? "now" : i < at ? "past" : "next";
    if (dot.dataset.s !== s) dot.dataset.s = s;
  });
  // The first screen keeps the plain stepper. After it, the current step breathes and leans toward
  // the next dot (see .dots[data-lean] in app.css); the last step has nowhere to lean.
  const lean = at > 0 && at < screens.length - 1 ? "1" : "";
  if ((list.dataset.lean || "") !== lean) list.dataset.lean = lean;
}

function drawButtons() {
  const screen = SCREENS[screens[at]];
  const next = screen.next();
  const button = $("#next");
  const html = esc(next.label) + (next.retry ? "" : ARROW);
  if (button.dataset.html !== html) {
    button.innerHTML = html;
    button.dataset.html = html;
  }
  button.disabled = !next.ok;
  setText($("#back"), t.back);
  $("#back").hidden = at === 0 || screen.noBack || screens[at - 1] === "install";
  setText($("#skip"), t.skip);
  $("#skip").hidden = !screen.skip;
}

function render(direction) {
  const id = screens[at];
  const screen = SCREENS[id];
  const box = $("#screen");
  if (drawn !== id) {
    box.innerHTML = screen.draw();
    box.classList.toggle("fixed", Boolean(screen.fixed));
    drawn = id;
    if (screen.enter) screen.enter();
    // Forward comes in from the right, back from the left: the same path both ways.
    box.getAnimations().forEach((a) => a.cancel());
    enter(box, { x: direction < 0 ? -28 : direction > 0 ? 28 : 0, y: 0 });
  }
  // A screen that fails to draw must never take the buttons with it: that is a window nobody can leave.
  try {
    if (screen.live) screen.live();
  } catch (error) {
    console.error(error);
    api("/api/event", { text: `draw error on ${id}: ${error && error.message}` }).catch(() => {});
  }
  // A screen drawn before the manifest was read may hold a film this workflow doesn't want.
  if (noFilm()) document.querySelectorAll("#screen .hero").forEach((hero) => hero.remove());
  const crumb = $("#crumb");
  setText(crumb, state.workflow.name || "");
  crumb.hidden = !state.workflow.name;
  drawDots();
  drawButtons();
}

function move(by) {
  const from = screens[at];
  at = Math.max(0, Math.min(screens.length - 1, at + by));
  render(by);
  // Into install.log, so a "stuck on step X" report says which screens were reached and with what.
  const next = SCREENS[screens[at]].next();
  api("/api/event", { text: `screen ${from} -> ${screens[at]} (continue ${next.ok ? "on" : "off"})` }).catch(() => {});
}

async function poll() {
  try {
    state = await api("/api/state");
    t = T[state.lang] || T.en;
    document.documentElement.lang = state.lang;
    const wanted = plan();
    if (!screens.length || wanted.join() !== screens.join()) {
      // A screen added or dropped mid-way (the health screen once the check reports) must not move
      // the buyer to a different screen: stay on the same one at its new place.
      const current = screens[at];
      screens = wanted;
      if (current && screens.includes(current)) at = screens.indexOf(current);
    }
    render(0);
    if (!shown) {
      shown = true;
      // After the first screen is painted, tell the terminal it can stop waiting for the window.
      setTimeout(() => api("/api/shown", {}).catch(() => {}), 150);
    }
  } catch {
    /* the server is closing */
  }
}
let shown = false;

/* ------------------------------------------------ input */
$("#next").addEventListener("click", async () => {
  const screen = SCREENS[screens[at]];
  $("#next").disabled = true;
  const result = screen.go ? await screen.go() : true;
  if (result !== false) move(1);
  else poll();
});
$("#back").addEventListener("click", () => move(-1));
$("#skip").addEventListener("click", () => move(1));

document.addEventListener("click", async (event) => {
  const target = event.target.closest("button");
  if (!target) return;
  if (target.dataset.manual) {
    await api("/api/connect/manual", { id: target.dataset.manual });
    poll();
  } else if (target.dataset.verify) {
    await api("/api/connect/verify", { id: target.dataset.verify });
    poll();
  } else if (target.dataset.app) {
    await api("/api/connect/app", { id: target.dataset.app });
    poll();
  } else if (target.dataset.add) {
    target.disabled = true;
    await api("/api/connect/add", { id: target.dataset.add });
    poll();
  } else if (target.dataset.recheck) {
    await api("/api/connect/check", {});
    poll();
  } else if (target.dataset.terminal) {
    api("/api/terminal", { command: target.dataset.terminal });
  } else if (target.id === "openlog") {
    api("/api/log", {});
  } else if (target.id === "copy") {
    try {
      await navigator.clipboard.writeText(target.dataset.value);
    } catch {
      const area = Object.assign(document.createElement("textarea"), { value: target.dataset.value });
      document.body.append(area);
      area.select();
      document.execCommand("copy");
      area.remove();
    }
    if (!target.classList.contains("icon-btn")) {
      const label = target.textContent;
      target.textContent = t.copied;
      setTimeout(() => { target.textContent = label; }, 2000);
    } else {
      target.innerHTML = TICK_ICON;
      target.setAttribute("aria-label", t.copied);
      setTimeout(() => {
        target.innerHTML = COPY_ICON;
        target.setAttribute("aria-label", t.copy);
      }, 2000);
    }
  } else if (target.id === "agent") {
    const action = claudeAction();
    if (action) api(action.path, action.body || {});
  }
});

poll();
setInterval(poll, 400);
