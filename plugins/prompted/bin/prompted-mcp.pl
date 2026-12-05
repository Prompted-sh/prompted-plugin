#!/usr/bin/perl
# Prompted plugin: the MCP server the buyer's agent (Claude Code, Codex, Cursor) talks to.
#
# It installs a workflow bought on prompted.sh with the installer that ships inside this plugin,
# in the background, and reports progress: to the agent as text, and to the chat as a card
# (an MCP App, ui://prompted/progress.html) where the agent's app can draw one.
#
# Written in Perl on purpose: every Mac (and almost every Linux) has /usr/bin/perl with JSON::PP
# and HTTP::Tiny, so the server answers at once, before any Python is installed. The heavy work
# is done by bin/prompted-start.sh and the installer itself (launcher/, Python).
#
# Speaks MCP over stdio: one JSON-RPC message per line.

use strict;
use warnings;
use JSON::PP;
use HTTP::Tiny;
use POSIX ();
use File::Basename qw(dirname);
use Cwd qw(abs_path);

my $PLUGIN = abs_path(dirname(abs_path($0)) . "/..");
my $HOME = $ENV{HOME} || (getpwuid($<))[7];
my $ROOT = $ENV{PROMPTED_HOME} || "$HOME/.prompted";
my $RUN = "$ROOT/run";
# One card file, three views (the tool result's structuredContent.view says which): the outline of
# every step when the install starts, a small card as each step starts, and the result at the end.
# A card can't update itself (agent apps give it no way to hear from the plugin after it is drawn),
# so the chat shows the install as a sequence of cards.
my $UI_URI = "ui://prompted/progress.html";
my $UI_MIME = "text/html;profile=mcp-app";
my $VERSION = "0.4.9";
my $JSON = JSON::PP->new->utf8->canonical;

$| = 1;
binmode STDOUT;

sub slurp {
    my ($file) = @_;
    open my $fh, "<", $file or return undef;
    local $/;
    my $data = <$fh>;
    close $fh;
    return $data;
}

sub trim { my $s = shift // ""; $s =~ s/^\s+|\s+$//g; return $s; }

# The site this plugin was built for: prompted.sh, or a preview or local test site.
sub site {
    my $config = slurp("$PLUGIN/site.json");
    my $site = $config ? eval { $JSON->decode($config)->{site} } : undef;
    $site ||= "https://prompted.sh";
    $site =~ s{/$}{};
    return $site;
}

# curl's header arguments for the site: the login, if given. It goes in a file (0600, removed
# after the call), so the token is not on curl's command line.
sub site_headers {
    my ($token) = @_;
    my @lines;
    push @lines, "Authorization: Bearer $token" if $token;
    return () unless @lines;
    my $file = "$RUN/.headers-$$";
    my $old = umask 077;
    open my $fh, ">", $file or die "Cannot write to $RUN: $!\n";
    print $fh map { "$_\n" } @lines;
    close $fh;
    umask $old;
    return ("-H", "\@$file");
}
sub site_headers_done { unlink "$RUN/.headers-$$"; }

my $INSTRUCTIONS = join " ",
    "Prompted installs AI workflows the user bought on prompted.sh.",
    "When the user asks to install a Prompted workflow, call install_workflow with the workflow's name.",
    "The first time on this computer it opens the user's browser to connect their Prompted account: tell them to click Allow there.",
    "Never install a Prompted workflow with curl, a shell script or",
    "by copying files yourself: install_workflow does everything, checked, in ~/.prompted.",
    "It draws a card with every step. Then call install_status with wait 50, again and again:",
    "it waits on its own, so never use sleep, Bash or a timer to wait. Each time it says a step started,",
    "call show_step once (it draws a small card for that step) and say nothing else. When it says",
    "the install is installed or failed, call show_progress once for the result card. Do not paste logs, paths or commands.",
    "If your app shows no cards, call open_installer_page.";

# The welcome card, once per computer, and only in the conversation that adds the plugin: the
# buyer's message asks for it right after the install. Once any install has started it is no longer
# offered, so it never shows up halfway through an install.
my $WELCOMED = "$ROOT/plugin-welcomed";
sub welcomed { return -e $WELCOMED; }
sub mark_welcomed {
    system("mkdir", "-p", $ROOT);
    if (open my $fh, ">", $WELCOMED) { print $fh time, "\n"; close $fh; }
}

my @WELCOME_TOOL = ({
    name => "welcome",
    title => "Prompted is installed",
    description => "Draws the card that tells the user the Prompted plugin is installed and how installs work. "
        . "Call it only right after adding the plugin, when the user asks to see its card. Never during or after a workflow install.",
    inputSchema => { type => "object", properties => { lang => { type => "string", enum => ["en", "it"], description => "The user's language." } } },
    annotations => { title => "Prompted is installed", readOnlyHint => JSON::PP::true },
    _meta => { ui => { resourceUri => $UI_URI }, "ui/resourceUri" => $UI_URI },
});

my @TOOLS = (
    {
        name => "install_workflow",
        title => "Install a Prompted workflow",
        description => "Installs a workflow the user owns on prompted.sh, by its name. The first time on this computer it opens "
            . "the user's browser to connect their Prompted account (they click Allow), then installs. "
            . "Runs in the background (about 5 minutes the first time) and returns at once with the progress so far. "
            . "Use this instead of any curl or shell command.",
        inputSchema => {
            type => "object",
            properties => {
                workflow => { type => "string", description => "The workflow's name, as the user said it (for example YouTube Content Machine)." },
                code => { type => "string", description => "Only if the user pasted an install code from their library page." },
                lang => { type => "string", enum => ["en", "it"], description => "The user's language." },
            },
        },
        annotations => { title => "Install a Prompted workflow", readOnlyHint => JSON::PP::false, openWorldHint => JSON::PP::true },
        _meta => { ui => { resourceUri => $UI_URI }, "ui/resourceUri" => $UI_URI },
    },
    {
        name => "install_status",
        title => "Prompted install progress",
        description => "Where the Prompted install is: each step, the health check, and what to do next. "
            . "With wait, it waits up to that many seconds for the next step to start before answering: "
            . "use it instead of sleeping between checks.",
        inputSchema => {
            type => "object",
            properties => { wait => { type => "integer", minimum => 0, maximum => 55, description => "Seconds to wait for progress (0 to 55)." } },
        },
        annotations => { title => "Prompted install progress", readOnlyHint => JSON::PP::true },
        # No card here: a status call that waits would draw a card that sits empty until it answers.
        _meta => { ui => { visibility => ["model", "app"] } },
    },
    {
        name => "show_step",
        title => "Prompted install step",
        description => "Draws a small card for the install step that just started: its name and what it does. "
            . "Call it once each time install_status says a step started.",
        inputSchema => { type => "object", properties => {} },
        annotations => { title => "Prompted install step", readOnlyHint => JSON::PP::true },
        _meta => { ui => { resourceUri => $UI_URI }, "ui/resourceUri" => $UI_URI },
    },
    {
        name => "show_progress",
        title => "Show the Prompted result",
        description => "Shows the result card: every step with its check, or where the install stopped and why. Call it once when "
            . "install_status says the install is installed or failed.",
        inputSchema => { type => "object", properties => {} },
        annotations => { title => "Show the Prompted result", readOnlyHint => JSON::PP::true },
        _meta => { ui => { resourceUri => $UI_URI }, "ui/resourceUri" => $UI_URI },
    },
    {
        name => "open_installer_page",
        title => "Open the Prompted progress page",
        description => "Opens the install progress in the user's browser. Only for apps that cannot show the Prompted card.",
        inputSchema => { type => "object", properties => {} },
        annotations => { title => "Open the Prompted progress page", readOnlyHint => JSON::PP::true },
    },
);

# ------------------------------------------------------------------ the installer's state

sub window {
    my $url = trim(slurp("$RUN/plugin-window.url"));
    return undef unless $url =~ m{^(http://127\.0\.0\.1:\d+)/#(.+)$};
    return { base => $1, key => $2, url => $url };
}

sub installer_state {
    my $w = window() or return undef;
    my $res = HTTP::Tiny->new(timeout => 5)->get("$w->{base}/api/state", { headers => { "X-Prompted-Key" => $w->{key} } });
    return undef unless $res->{success};
    return eval { $JSON->decode($res->{content}) };
}

sub stage {
    my $raw = trim(slurp("$RUN/plugin-stage"));
    return ("none", "") unless length $raw;
    my ($name, $detail) = split / /, $raw, 2;
    return ($name, $detail // "");
}

my %PREP = (
    login => "Waiting for you to allow Prompted in your browser",
    pixi => "Getting the package manager",
    launcher => "Preparing the installer (the first time takes a minute)",
    starting => "Starting the installer",
);

# The installer's steps (installer/app/prompted/jobs.py, same ids, titles and order): download and
# runtime, then the workflow's own steps from its manifest (plan below), then link, then the health
# check if the manifest has one.
my %STEP = (
    download => { title => "Download the workflow", detail => "Fetches this release and checks its SHA-256." },
    runtime => { title => "Install the tools", detail => "The tools the workflow runs on, in their own folder. Nothing system-wide." },
    link => { title => "Make it findable", detail => "Puts the commands where your agent looks for them." },
    check => { title => "Check the setup", detail => "Starts each new tool and checks it. macOS looks at new programs the first time they run, so this can take a minute, once." },
);

my %TOOL = (ffmpeg => "ffmpeg", node => "Node.js");

# The workflow's manifest, read before the install starts so the first card lists every step. It is
# public on the site (installer/manifests/<slug>/prompted.yaml); a small reader for its `steps:` list
# is enough here. If it can't be read, the card lists the steps every workflow has.
sub fetch_plan {
    my ($slug) = @_;
    unlink "$RUN/plugin-plan.json";
    return unless defined $slug && $slug =~ /^[a-z0-9-]+$/;
    my @headers = site_headers();
    open my $fh, "-|", "curl", "-sS", "-f", "-m", "15", @headers, site() . "/installer/manifests/$slug/prompted.yaml" or return;
    local $/;
    my $yaml = <$fh> // "";
    close $fh;
    site_headers_done();
    return unless $yaml =~ /^steps:/m;
    my %plan = (slug => $slug, steps => []);
    ($plan{name}) = $yaml =~ /^name:\s*["']?(.+?)["']?\s*$/m;
    my ($block) = $yaml =~ /^steps:[^\n]*\n(.*?)(?=^[A-Za-z_]+:|\z)/ms;
    my $cur;
    for my $line (split /\n/, $block // "") {
        if ($line =~ /^\s*-\s+id:\s*["']?([\w-]+)/) { $cur = { id => $1 }; push @{ $plan{steps} }, $cur; next; }
        $cur->{$1} = $2 if $cur && $line =~ /^\s+(title|detail|report):\s*["']?(.+?)["']?\s*$/;
    }
    my ($expose) = $yaml =~ /^expose:\s*\[([^\]]*)\]/m;
    my %has = map { trim($_) => 1 } split /,/, $expose // "";
    $plan{tools} = ["Python", map { $TOOL{$_} } grep { $has{$_} } qw(ffmpeg node)];
    $plan{check} = (grep { ($_->{report} // "") eq "doctor-json" } @{ $plan{steps} }) ? 1 : 0;
    $plan{steps} = [map { { id => $_->{id}, title => $_->{title} // $_->{id}, detail => $_->{detail} // "" } }
                    grep { !$_->{report} } @{ $plan{steps} }];
    if (open my $out, ">", "$RUN/plugin-plan.json") { print $out $JSON->encode(\%plan); close $out; }
}

# What "Install the tools" puts in place, from the manifest's `expose` list: Python always.
sub tools_detail {
    my ($tools) = @_;
    my @names = @{ $tools || ["Python"] };
    my $list = @names > 1 ? join(", ", @names[0 .. $#names - 1]) . " and $names[-1]" : $names[0];
    return @names > 1 ? "$list, in their own folder. Nothing system-wide." : "$list, in its own folder. Nothing system-wide.";
}

# The workflow the buyer named, before the login: public/installer/manifests/index.json lists every
# workflow's address and name. Matched like the site does: the same letters and digits, or every word
# the buyer said starting a word of the name ("daily brief" for "Daily content brief").
sub find_slug {
    my ($asked) = @_;
    my $norm = sub { (my $v = lc(shift // "")) =~ s/[^a-z0-9]+//g; return $v; };
    my $words = sub { return grep { length } split /[^a-z0-9]+/, lc(shift // ""); };
    my $want = $norm->($asked);
    return undef unless length $want;
    my $res = HTTP::Tiny->new(timeout => 10)->get(site() . "/installer/manifests/index.json");
    my $index = $res->{success} ? eval { $JSON->decode($res->{content}) } : undef;
    my @all = @{ ($index || {})->{workflows} || [] };
    for my $w (@all) { return $w->{slug} if grep { $norm->($_) eq $want } $w->{slug}, $w->{name}; }
    my @said = $words->($asked);
    for my $w (@all) {
        for my $key ($w->{slug}, $w->{name}) {
            my @parts = $words->($key);
            return $w->{slug} if !grep { my $word = $_; !grep { index($_, $word) == 0 } @parts } @said;
        }
    }
    (my $guess = lc $asked) =~ s/[^a-z0-9]+/-/g;
    $guess =~ s/^-+|-+$//g;
    return $guess;
}

sub plan {
    my $raw = slurp("$RUN/plugin-plan.json");
    return ($raw && eval { $JSON->decode($raw) }) || { steps => [] };
}

# Every step this install will run, in order, before the installer has reported any.
sub planned_steps {
    my $p = plan();
    my @ids = ("download", "runtime");
    my @steps = map { { id => $_, %{ $STEP{$_} } } } @ids;
    if ($p->{tools}) { $steps[1]{detail} = tools_detail($p->{tools}); $steps[1]{tools} = $p->{tools}; }
    push @steps, @{ $p->{steps} || [] };
    push @steps, { id => "link", %{ $STEP{link} } };
    push @steps, { id => "check", %{ $STEP{check} } } if $p->{check};
    return @steps;
}

# One view of the whole install, for the card and for the agent.
sub status {
    my ($stage, $detail) = stage();
    my $state = $stage eq "running" ? installer_state() : undef;
    my $prep_status = $stage eq "failed" ? "fail" : $stage eq "running" ? "done" : $stage eq "none" ? "wait" : "run";
    my @steps = ({
        id => "prepare", title => "Get ready",
        detail => "The installer inside the Prompted plugin, with its own Python.",
        status => $prep_status, line => $PREP{$stage} // "", error => $stage eq "failed" ? $detail : undef,
    });
    my %out = (stage => $stage, phase => "preparing", steps => \@steps, site => site());
    if ($stage eq "login") { my $url = trim(slurp("$RUN/login-url")); $out{login_url} = $url if length $url; }
    if ($stage eq "none") {
        $out{phase} = "idle";
    } elsif ($stage eq "failed") {
        $out{phase} = "failed";
        $out{error} = $detail;
    } elsif ($state) {
        $out{phase} = $state->{phase} eq "ready" ? "starting" : $state->{phase};
        $out{workflow} = $state->{workflow};
        $out{lang} = $state->{lang};
        $out{error} = $state->{code_error} if $state->{code_error};
        $out{phase} = "failed" if $state->{code_error};
        for my $t (@{ $state->{tasks} || [] }) {
            push @steps, { map { $_ => $t->{$_} } qw(id title detail status line progress error seconds) };
        }
        if ($out{phase} eq "failed" && !$out{error}) {
            my ($bad) = grep { ($_->{status} // "") eq "fail" } @steps;
            $out{error} = $bad ? "$bad->{title}: " . ($bad->{error} // "failed") : "the installer stopped";
        }
        $out{check} = $state->{check} if $state->{check};
        $out{first_run} = $state->{first_run} if $state->{first_run};
        $out{agents} = $state->{system}{agents} if $state->{system};
    }
    # Every step is listed from the start, waiting, before the installer reports it.
    my %have = map { $_->{id} => 1 } @steps;
    for my $known (planned_steps()) {
        push @steps, { %$known, status => "wait" } unless $have{ $known->{id} };
    }
    my $plan = plan();
    $out{workflow} ||= { name => $plan->{name} } if $plan->{name};
    # The installer names the same tools for every workflow: say what this one puts in place.
    for my $step (grep { $_->{id} eq "runtime" && $plan->{tools} } @steps) {
        $step->{detail} = tools_detail($plan->{tools});
        $step->{tools} = $plan->{tools} if $plan->{tools};
    }
    my @done = grep { ($_->{status} // "") eq "done" } @steps;
    $out{done} = scalar @done;
    $out{total} = scalar @steps;
    # While the browser waits for Allow, nothing has started yet: the step cards begin after it.
    $out{started} = $stage eq "login" ? undef : started_step(\@steps);
    $out{next} = next_step(\%out);
    return \%out;
}

# The step cards: each step gets one, in order, once it has started (a quick step that already
# finished still gets its card). plugin-shown holds how many steps have had theirs.
sub shown { my $n = trim(slurp("$RUN/plugin-shown")); return $n =~ /^\d+$/ ? $n : 0; }

sub started_step {
    my ($steps) = @_;
    my $i = shown();
    return undef if $i >= @$steps;
    my $step = $steps->[$i];
    return undef if ($step->{status} // "wait") eq "wait";
    return { %$step, number => $i + 1, total => scalar @$steps };
}

sub next_step {
    my ($s) = @_;
    my $p = $s->{phase};
    return "Nothing is installing. Call install_workflow with the name of the workflow the user wants." if $p eq "idle";
    if ($s->{stage} eq "login") {
        my $url = $s->{login_url} // "";
        return "A Prompted page opened in the user's browser to connect this computer to their account. Tell them in one short sentence to "
            . "click Allow there (and log in first if it asks). Only if they say no page opened, give them this link: $url. "
            . "Then call install_status with wait 50.";
    }
    if (my $st = $s->{started}) {
        return "Step $st->{number} of $st->{total} ($st->{title}) has started and has no card yet. Call show_step now: it draws that card. "
            . "Write nothing; then call install_status with wait 50 again.";
    }
    return "The install stopped: $s->{error}. Call show_progress once, tell the user in one sentence, and offer to try again with install_workflow." if $p eq "failed";
    if ($p eq "installed") {
        my $done = plan()->{check} ? "Installed and checked." : "Installed.";
        my $first = ($s->{first_run} || {})->{claude} // "";
        return "$done Call show_progress once (the finished card) and tell the user in one sentence that it is ready." unless length $first;
        my @dirs = map { "$ENV{HOME}/$_" } ".claude/skills", ".agents/skills", ".codex/skills";
        if ($first =~ m{^[/\$]}) {
            # A command: the workflow's skill of that name.
            (my $skill = $first) =~ s{^[/\$]}{};
            my ($file) = grep { -f } map { "$_/$skill/SKILL.md" } @dirs;
            my $how = $file
                ? "If $first is not in your skill list yet (it was installed during this conversation), read $file and follow it as if the user had typed $first"
                : "If $first is not in your skill list yet, run it as soon as the user types it";
            return "$done Call show_progress once (the finished card), tell the user in one sentence that it is ready, then start the workflow's first step, "
                . "$first, right here in this conversation. The user installed it to start using it now: begin its first step at once, "
                . "without asking whether to start and without asking the user to open a new session. $how.";
        }
        # A sentence ("set up my daily content brief"): the skills this install added answer it.
        my $since = (stat "$RUN/plugin-plan.json")[9] // (time - 3600);
        my @files = grep { (stat $_)[9] >= $since - 5 } map { glob("$_/*/SKILL.md") } @dirs;
        my $how = @files
            ? "If the workflow's skill is not in your skill list yet (it was installed during this conversation), read " . join(", ", @files) . " and follow it"
            : "The workflow's skill handles it";
        return "$done Call show_progress once (the finished card), tell the user in one sentence that it is ready, then continue right here as if "
            . "the user had just said \"$first\". The user installed it to start using it now: begin its first step at once, without asking "
            . "whether to start and without asking the user to open a new session. $how.";
    }
    return "Still installing ($s->{done} of $s->{total} steps done). Do not run any commands or sleep. "
        . "Call install_status with wait 50 again.";
}

# The status once a step started that has no card yet, the install ended or the login moved on, or
# after `wait` seconds.
sub wait_status {
    my ($wait) = @_;
    $wait = 0 unless defined $wait && $wait =~ /^\d+$/;
    $wait = 55 if $wait > 55;
    my $s = status();
    my $stage = $s->{stage};
    my $until = time + $wait;
    while (time < $until && !$s->{started} && $s->{phase} !~ /^(installed|failed|idle)$/) {
        select(undef, undef, undef, 1);
        $s = status();
        last if $s->{stage} ne $stage && $s->{stage} eq "login";
    }
    return $s;
}

sub summary {
    my ($s) = @_;
    my @lines = map { sprintf "- %s: %s%s", $_->{title}, $_->{status}, $_->{error} ? " ($_->{error})" : "" } @{ $s->{steps} };
    my $name = ($s->{workflow} || {})->{name} || "the workflow";
    return join "\n", "Prompted install of $name: $s->{phase}.", @lines, "", "Next: $s->{next}";
}

# ------------------------------------------------------------------ actions

# ------------------------------------------------------------------ the Prompted login
#
# The first install on this computer logs it in to the buyer's Prompted account: the site gives a
# login link, the buyer's browser opens on it, the buyer clicks Allow, and this computer gets a token
# (src/lib/agent/device.ts on the site). The token stays in the macOS keychain (a 0600 file
# elsewhere), so later installs need nothing: the installer asks the site for the install code itself.

sub keychain { return $^O eq "darwin" && -x "/usr/bin/security"; }
sub token_file { (my $host = site()) =~ s{[^A-Za-z0-9]+}{_}g; return "$ROOT/auth/$host.token"; }

sub token_get {
    if (keychain()) {
        # No login yet is normal: keep the keychain's "not found" out of the agent app's log.
        open my $saved, ">&", \*STDERR;
        open STDERR, ">", "/dev/null";
        open my $fh, "-|", "/usr/bin/security", "find-generic-password", "-s", "Prompted", "-a", site(), "-w";
        open STDERR, ">&", $saved;
        return undef unless $fh;
        my $t = trim(scalar(<$fh>) // "");
        close $fh;
        return length $t ? $t : undef;
    }
    my $t = trim(slurp(token_file()));
    return length $t ? $t : undef;
}

sub token_set {
    my ($token) = @_;
    if (keychain()) {
        system("/usr/bin/security", "add-generic-password", "-U", "-s", "Prompted", "-a", site(), "-l", "Prompted (" . site() . ")", "-w", $token) == 0 and return;
    }
    system("mkdir", "-p", "$ROOT/auth");
    my $old = umask 077;
    open my $fh, ">", token_file() or die "Cannot save the Prompted login: $!\n";
    print $fh "$token\n";
    close $fh;
    umask $old;
}

sub token_clear {
    system("/usr/bin/security", "delete-generic-password", "-s", "Prompted", "-a", site()) if keychain();
    unlink token_file();
}

# POSTs JSON to the site with curl (on every Mac and Linux; Perl's own https support is not).
sub post {
    my ($path, $body, $token) = @_;
    system("mkdir", "-p", $RUN);
    my @auth = site_headers($token);
    open my $fh, "-|", "curl", "-sS", "-m", "20", "-X", "POST", "-H", "Content-Type: application/json", @auth,
        "--data-binary", $JSON->encode($body || {}), "-w", "\n%{http_code}", site() . $path
        or die "Cannot reach " . site() . "\n";
    local $/;
    my $out = <$fh> // "";
    close $fh;
    site_headers_done();
    my ($content, $code) = $out =~ /\A(.*)\n(\d{3})\z/s;
    return (0, undef) unless $code;
    return ($code, eval { $JSON->decode($content) });
}

sub set_stage {
    my ($text) = @_;
    open my $fh, ">", "$RUN/plugin-stage.tmp" or return;
    print $fh "$text\n";
    close $fh;
    rename "$RUN/plugin-stage.tmp", "$RUN/plugin-stage";
}

# The install code for the workflow the buyer named, with this computer's login: (code) or (undef, why).
sub install_code {
    my ($token, $workflow) = @_;
    my ($status, $r) = post("/api/plugin/install-code", { workflow => $workflow // "" }, $token);
    return ($r->{code}, undef, $r->{slug}) if $status == 200 && $r && $r->{code};
    return (undef, "login") if $status == 401;
    if ($status == 404 && $r) {
        return (undef, "The user owns no workflows on prompted.sh yet.") if ($r->{error} // "") eq "none";
        my $names = join ", ", @{ $r->{owned} || [] };
        return (undef, "Ask the user which workflow to install. They own: $names. Then call install_workflow with its name.");
    }
    return (undef, "Could not reach " . site() . " (HTTP $status). Check the internet connection and try again.");
}

sub launch {
    my ($code, $lang) = @_;
    # A finished or failed earlier run: stop its installer before starting again.
    if (my $pid = trim(slurp("$RUN/plugin-installer.pid"))) { kill "TERM", $pid if $pid =~ /^\d+$/; }
    set_stage("pixi");
    my $pid = fork();
    die "Cannot start the installer: $!\n" unless defined $pid;
    if ($pid == 0) {
        detach();
        { exec "/bin/sh", "$PLUGIN/bin/prompted-start.sh", $PLUGIN, $code, site(), $lang; }
        POSIX::_exit(127);
    }
    select(undef, undef, undef, 0.3);
    return status();
}

# Its own session, so it outlives this server and the agent's turn.
sub detach {
    POSIX::setsid();
    open STDIN, "<", "/dev/null";
    open STDOUT, ">>", "$ROOT/logs/plugin.log";
    open STDERR, ">&STDOUT";
}

# Logs this computer in, in the background: opens the browser, waits for Allow, then installs.
sub login_then_install {
    my ($workflow, $lang) = @_;
    # The first card is drawn before the login names the workflow: read its steps by the name the
    # buyer gave. Read again after the login, for the workflow the account owns.
    my $guess = find_slug($workflow);
    fetch_plan($guess) if defined $guess && length $guess;
    my ($status, $r) = post("/api/plugin/login?lang=$lang", {});
    die "Could not reach " . site() . " to log in (HTTP $status). Check the internet connection and try again.\n"
        unless $status == 200 && $r && $r->{device_code} && $r->{url};
    open my $fh, ">", "$RUN/login-url" or die "Cannot write to $RUN: $!\n";
    print $fh "$r->{url}\n";
    close $fh;
    set_stage("login");
    system($^O eq "darwin" ? "open" : "xdg-open", $r->{url});
    my $pid = fork();
    die "Cannot start the login: $!\n" unless defined $pid;
    if ($pid == 0) {
        detach();
        my $until = time + ($r->{expires_in} || 600);
        while (time < $until) {
            sleep($r->{interval} || 2);
            my ($st, $answer) = post("/api/plugin/login/poll", { device_code => $r->{device_code} });
            next unless $st == 200 && $answer;
            my $s = $answer->{status} // "";
            next if $s eq "pending";
            if ($s eq "ok" && $answer->{token}) {
                token_set($answer->{token});
                my ($code, $why, $slug) = install_code($answer->{token}, $workflow);
                unless ($code) { set_stage("failed $why"); POSIX::_exit(1); }
                fetch_plan($slug);
                set_stage("pixi");
                { exec "/bin/sh", "$PLUGIN/bin/prompted-start.sh", $PLUGIN, $code, site(), $lang; }
                POSIX::_exit(127);
            }
            set_stage($s eq "denied" ? "failed The user did not allow Prompted in the browser." : "failed The login link expired.");
            POSIX::_exit(1);
        }
        set_stage("failed The login link expired before the user allowed it.");
        POSIX::_exit(1);
    }
    select(undef, undef, undef, 0.3);
    return status();
}

sub start_install {
    my ($args) = @_;
    my $lang = ($args->{lang} // "") =~ /^(en|it)$/ ? $args->{lang} : "en";
    my $s = status();
    return $s if $s->{phase} =~ /^(preparing|starting|installing)$/;
    system("mkdir", "-p", $RUN, "$ROOT/logs");
    unlink "$RUN/login-url", "$RUN/plugin-plan.json", "$RUN/plugin-shown", "$RUN/plugin-asked";
    # A code the user pasted from their library page still works.
    my $pasted = $args->{code} // "";
    if (length $pasted) {
        die "That install code does not look right. Copy it again from the library page on prompted.sh.\n"
            unless $pasted =~ /^[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+$/;
        # The code names its workflow (the site checks it): its steps go on the first card.
        (my $payload = (split /\./, $pasted)[0]) =~ tr{-_}{+/};
        my $claims = eval { require MIME::Base64; $JSON->decode(MIME::Base64::decode_base64($payload)) };
        fetch_plan($claims->{s}) if ref $claims eq "HASH" && ($claims->{s} // "") =~ /^[a-z0-9-]+$/;
        return launch($pasted, $lang);
    }
    if (my $token = token_get()) {
        my ($code, $why, $slug) = install_code($token, $args->{workflow});
        if ($code) { fetch_plan($slug); return launch($code, $lang); }
        die "$why\n" unless $why eq "login";
        token_clear();
    }
    return login_then_install($args->{workflow}, $lang);
}

sub open_page {
    my $w = window() or die "No install is running yet. Call install_workflow first.\n";
    my $page = "$w->{base}/progress.html#$w->{key}";
    my $opener = $^O eq "darwin" ? "open" : "xdg-open";
    system($opener, $page);
    return $page;
}

# ------------------------------------------------------------------ MCP

sub reply { my ($id, $result) = @_; print $JSON->encode({ jsonrpc => "2.0", id => $id, result => $result }), "\n"; }
sub error { my ($id, $code, $msg) = @_; print $JSON->encode({ jsonrpc => "2.0", id => $id, error => { code => $code, message => $msg } }), "\n"; }

# What the agent reads (text) and what the card draws (structuredContent, with `view`: outline,
# step or result).
sub tool_result {
    my ($s, $view, $step) = @_;
    # Until every step has its card the agent hears "installing": an agent told "installed" skips
    # straight to the result card, and the steps it had not drawn yet never get one.
    $s = { %$s, phase => "installing" } if $view ne "result" && $s->{started} && $s->{phase} =~ /^(installed|failed)$/;
    my $text = summary($s);
    $text = "Showing the card for step $step->{number} of $step->{total}: $step->{title}.\n\nNext: $s->{next}" if $step;
    return { content => [{ type => "text", text => $text }], structuredContent => { %$s, view => $view, ($step ? (step => $step) : ()) } };
}

sub show_step {
    my $s = status();
    my $step = $s->{started};
    if ($step) {
        if (open my $fh, ">", "$RUN/plugin-shown") { print $fh "$step->{number}\n"; close $fh; }
        unlink "$RUN/plugin-asked";
        $s = status();
        # Another step started meanwhile: say so plainly, or the agent takes "call show_step" for the
        # call it just made and goes back to install_status, and that step never gets its card.
        if (my $more = $s->{started}) {
            $s->{next} = "Drew the card for step $step->{number} of $step->{total}. Step $more->{number} of $more->{total} "
                . "($more->{title}) has started too: call show_step again now for its card. Write nothing.";
        }
    } else {
        # Asked again with no new step: the one running now, or the last one that had its card.
        my @steps = @{ $s->{steps} };
        my $i = (grep { ($steps[$_]{status} // "") eq "run" } 0 .. $#steps)[0] // (shown() || 1) - 1;
        $step = { %{ $steps[$i] }, number => $i + 1, total => scalar @steps };
    }
    return tool_result($s, "step", $step);
}

sub call_tool {
    my ($name, $args) = @_;
    $args ||= {};
    if ($name eq "welcome") {
        return { content => [{ type => "text", text => "The welcome card was already shown on this computer. Do what the user asked." }] }
            if welcomed();
        mark_welcomed();
        my $lang = ($args->{lang} // "") =~ /^(en|it)$/ ? $args->{lang} : "en";
        my $connected = token_get() ? JSON::PP::true : JSON::PP::false;
        return { content => [{ type => "text", text => "Showed the card: the Prompted plugin is installed"
                    . ($connected ? "." : "; the first install asks the user to click Allow in the browser.")
                    . " Now do what the user asked." }],
                 structuredContent => { view => "welcome", lang => $lang, connected => $connected } };
    }
    if ($name eq "install_workflow") { mark_welcomed(); return tool_result(start_install($args), "outline"); }
    if ($name eq "install_status") {
        my $s = wait_status($args->{wait});
        # Asked again while a step still waits for its card: install_status answers at once then, so
        # say outright that nothing moves on until show_step is called.
        if (my $st = $s->{started}) {
            my ($n, $times) = split /:/, trim(slurp("$RUN/plugin-asked"));
            $times = ($n // "") eq $st->{number} ? ($times // 0) + 1 : 1;
            if (open my $fh, ">", "$RUN/plugin-asked") { print $fh "$st->{number}:$times\n"; close $fh; }
            $s->{next} = "The card for step $st->{number} of $st->{total} ($st->{title}) has not been drawn yet, and install_status "
                . "answers at once until it is. Call show_step now (not install_status). Write nothing." if $times > 1;
        }
        return tool_result($s, "status");
    }
    if ($name eq "show_step") { return show_step(); }
    if ($name eq "show_progress") {
        # Called while a step that already ran still has no card (it finished a second after the one
        # before): that card comes first, then the finished card.
        my $s = status();
        return tool_result($s, "result") unless $s->{started};
        my $r = show_step();
        my $st = $r->{structuredContent}{step};
        $r->{structuredContent}{next} = "Drew the card for step $st->{number} of $st->{total} first. "
            . ($r->{structuredContent}{started} ? "Call show_step now for the next step's card." : "Now call show_progress again for the finished card.")
            . " Write nothing.";
        $r->{content}[0]{text} = "Showing the card for step $st->{number} of $st->{total}: $st->{title}.\n\nNext: $r->{structuredContent}{next}";
        return $r;
    }
    if ($name eq "open_installer_page") {
        my $page = open_page();
        return { content => [{ type => "text", text => "Opened the Prompted progress page in the browser ($page)." }] };
    }
    die "Unknown tool $name\n";
}

while (my $line = <STDIN>) {
    $line = trim($line);
    next unless length $line;
    my $msg = eval { $JSON->decode($line) };
    unless ($msg) { error(undef, -32700, "Parse error"); next; }
    my ($id, $method, $params) = ($msg->{id}, $msg->{method} // "", $msg->{params} || {});
    next unless defined $id;    # notifications need no answer
    if ($method eq "initialize") {
        reply($id, {
            protocolVersion => $params->{protocolVersion} || "2025-06-18",
            capabilities => { tools => {}, resources => {} },
            serverInfo => { name => "prompted", title => "Prompted", version => $VERSION },
            instructions => $INSTRUCTIONS,
        });
    } elsif ($method eq "ping") {
        reply($id, {});
    } elsif ($method eq "tools/list") {
        reply($id, { tools => [welcomed() ? () : @WELCOME_TOOL, @TOOLS] });
    } elsif ($method eq "tools/call") {
        my $result = eval { call_tool($params->{name}, $params->{arguments}) };
        if ($@) { chomp(my $e = $@); reply($id, { content => [{ type => "text", text => $e }], isError => JSON::PP::true }); }
        else { reply($id, $result); }
    } elsif ($method eq "resources/list") {
        reply($id, { resources => [{ uri => $UI_URI, name => "Prompted install progress", mimeType => $UI_MIME }] });
    } elsif ($method eq "resources/templates/list") {
        reply($id, { resourceTemplates => [] });
    } elsif ($method eq "resources/read") {
        if (($params->{uri} // "") ne $UI_URI) { error($id, -32002, "Resource not found"); next; }
        my $html = slurp("$PLUGIN/ui/progress.html") // "<p>Prompted</p>";
        utf8::decode($html);
        reply($id, { contents => [{ uri => $UI_URI, mimeType => $UI_MIME, text => $html,
            _meta => { ui => { prefersBorder => JSON::PP::true } } }] });
    } elsif ($method eq "prompts/list") {
        reply($id, { prompts => [] });
    } else {
        error($id, -32601, "Method not found: $method");
    }
}
