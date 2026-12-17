# packrat-cli

[![check](https://github.com/packratlabs/packrat-cli/actions/workflows/check.yml/badge.svg)](https://github.com/packratlabs/packrat-cli/actions/workflows/check.yml)

The Packrat CLI lets you work with [Packrat](https://packrat.sh) from your terminal. With it, you can:

- See how a pull request performed in production, with the analyst's verdict for each deploy.
- Schedule checks that the analyst runs later, such as "the nightly job ran without errors".
- Read Packrat pages, including reports linked from Packrat emails.
- Query your traces and logs with SQL.
- Scan a Rails project to see which observability tools it uses, and how to send each signal to
  Packrat.

## Install

Run the install script:

```
curl -fsSL https://packrat.sh/cli | sh
```

It downloads the newest release for your platform, verifies it against the release's
`checksums.txt`, and puts `packrat` in `~/.local/bin`. To install somewhere else, set
`PACKRAT_INSTALL_DIR`. `packrat` is a single binary with no dependencies.

Each release includes an archive for each platform below, and a `checksums.txt` file with the
SHA-256 checksum of each archive:

| Platform | Archive |
| --- | --- |
| macOS, Apple silicon | `packrat_darwin_arm64.tar.gz` |
| macOS, Intel | `packrat_darwin_amd64.tar.gz` |
| Linux, x86-64 | `packrat_linux_amd64.tar.gz` |
| Linux, arm64 | `packrat_linux_arm64.tar.gz` |
| Windows, x86-64 | `packrat_windows_amd64.zip` |

To install a release by hand, download the archive for your platform, verify it against
`checksums.txt`, extract it, and move `packrat` to a directory on your `PATH`.

To build from source instead, use Go 1.26: `make build` writes `bin/packrat`.

### Update

```
packrat update
```

`packrat update` downloads the newest release, verifies it against `checksums.txt`, and replaces
the `packrat` you ran with it, wherever it's installed.

When a newer release is out, a command that asks Packrat something ends with a notice on stderr, at
most once a day:

```
packrat 0.2.0 is available (you have 0.1.0). Run: packrat update
```

To turn the notice off, set `PACKRAT_NO_UPDATE_NOTICE=1`. If Packrat stops accepting your version,
commands fail with `packrat 0.1.0 is too old for this Packrat. Run packrat update.`

## Authenticate

Run `packrat login` to sign in with your browser:

```
$ packrat login
Your sign-in code is BCDF-GHJK.
Press Enter to open Packrat in your browser and sign in...
Opened your browser. If it did not open, go to:
  https://packrat.sh/cli/activate?code=BCDF-GHJK
Confirm that the page shows the code BCDF-GHJK, then sign in.
Waiting...
Signed in to Acme as dana@example.com.
```

Signing in creates an API key for you on this machine. The key belongs to you rather than to an
org: it opens every org you belong to, and an org you leave drops out at once. On macOS, the key is
stored in your login Keychain. On other platforms, it's stored in `~/.config/packrat/credentials.json`
with mode `0600`. On macOS, `credentials.json` holds only your email address and the key's id.

Each of your orgs lists the key on its API keys page, where you can revoke it. It stops working after
90 days unused. Run `packrat auth status` to see the key and the orgs it opens.

### Choose an org

Each command reads one of your orgs:

1. The org that `--org` or `PACKRAT_ORG` names, by its public id (`org_…`).
2. The org with the app that `--app` names, when only one of your orgs has it.
3. The org with an app that reads this checkout's GitHub repository (its `origin` remote).
4. Your only org, when you belong to one.

Otherwise the command fails and lists your orgs. `packrat auth status` marks the org that commands
read in the current directory:

```
$ packrat auth status
Signed in as dana@example.com.
Key key_7ha5k2m9x0qv, "CLI: dana-mbp", from packrat login.

Orgs
* Acme  org_5k2m9x0qv7ha
  Bolt  org_x0qv7ha5k2m9

* is the org commands read here: an app in it reads acme/shop, this checkout's origin.
```

To sign out and revoke the key, run `packrat logout`.

In CI, set `PACKRAT_API_KEY` to a key from an org's API keys page instead. That key opens its one
org. Commands use `PACKRAT_API_KEY` if it's set, and the key from `packrat login` otherwise. `packrat logout` doesn't affect `PACKRAT_API_KEY`.

## Commands

Run `packrat help` for a list of commands, and `packrat help COMMAND` for a command's usage.

### issues

`packrat issues` lists the app's unresolved issues in the order of its Issues page: the analyst's severity
first, then how many events and people each reaches. An issue marked `AI:` is one the analyst raised from
the data rather than an exception. The app is the one connected to this checkout's repository, or `--app`.

```
$ packrat issues
=== shop issues · unresolved, events over 14d

ID       SEVERITY  EVENTS  USERS  TITLE
SHOP-14  critical      41      9  AI: Gift card carts fail to pay
SHOP-12  high           6      2  ActiveRecord::RangeError: PG::NumericValueOutOfRange
SHOP-9   —              3      1  NoMethodError: undefined method 'total' for nil
```

`--status`, `--kind`, `--sort` and `--json` change what it lists; see `packrat help issues`.

`packrat issues show SHOP-9` reads one issue: its status, severity, counts and summary. For an error, it
also shows the latest event's exception with its in-app frames, innermost first, and the commonest value of
each tag. For an AI-detected issue, it lists the errors under it, its check with the command that shows it, and
its timeline newest first: the updates Packrat wrote, with the three newest in full, the check runs that changed
something, its moves and the pull requests that name it. `--json` has every update in full.

For the issue Packrat chose as the app's quick fix of the week, it also prints what production shows of the
failure (how often, since when, the input that triggers it and what is lost) and the other issues one fix
covers. Packrat suggests no fix. Name each covered issue in the pull request with "Fixes SHOP-9", so its
deploy resolves them.

`packrat check show chk_d2ps8ce3n1j9` reads one check: what it asks, the rule that passes or fails it, its SQL as
written, and its runs newest first with what each saw.

`packrat open` reads an issue's page link with `packrat issues show`, as it reads a pull request's link with
`packrat pr show`.

`packrat issues resolve SHOP-14`, `packrat issues archive SHOP-14` and `packrat issues reopen SHOP-14`
change an issue as the buttons on its Issues page do. `packrat issues priority SHOP-14 low` is a mail's Not now:
it takes the issue out of the morning mail and the Inbox until it reopens. `--reason` says why, and the analyst reads it in its
next daily summary:

```
$ packrat issues resolve SHOP-14 --reason "Gift cards moved to the new processor in #490."
Resolved SHOP-14.
Reason: Gift cards moved to the new processor in #490.
```

`archive` takes `--until escalating` (the default) or `--until forever`.

### pr show

`packrat pr show` shows how a pull request performed in production:

```
$ packrat pr show https://github.com/acme/shop/pull/482
=== #482 Cache the cart total
shop/production

Deploy    9f2c41e8, live 2026-10-14 16:02 UTC
Verdict   worked in part
Report    packrat open https://query.packrat.sh/reports/rep_5k2m9x0qv7ha

Asked for
  A faster cart page.

Evidence
  p95 went from 840 ms to 210 ms. 37 checkouts with a gift card show the wrong total.

Next
  Key the cache on gift cards.

=== Checks
STATUS               WHAT                                                     ID
due 20 Oct 21:00     Gift card checkouts charge the total the page shows.     chk_7ha5k2m9x0qv

Times are UTC. packrat check show <ID> prints the whole text.
```

`packrat pr archive 482 --reason "Reverted in #483."` stops a pending verification and cancels its open
checks, as Archive on PR Verifications does. `packrat pr unarchive 482` moves it back.

By default, the app is the one whose analyst is connected to the pull request's repository. For a
URL, that's the repository in the URL. For a number, it's the `origin` remote of the current
directory. To use a different app, pass `--app` or set `PACKRAT_APP`. Pass `--json` to output the API
response.

### pr checks set

`packrat pr checks set` declares the checks a pull request ships with. A check is SQL that returns one
row with a `seen` column, and conditions over that row. Once a deploy ships the pull request, Packrat
runs each check's SQL every five minutes until its window ends. Write the draft as JSON:

```json
[ { "title": "The cart is faster",
    "claim": "The p95 of GET /cart is under 300 ms.",
    "sql": "SELECT count(*) AS seen, quantile_cont(duration_ms, 0.95) AS p95_ms FROM packrat_spans(since := getvariable('deployed_at'), until := getvariable('until')) WHERE parent_span_id IS NULL AND name = 'GET /cart'",
    "pass_when": "p95_ms < 300", "fail_when": "p95_ms >= 300", "min_seen": 200, "window": "1d" } ]
```

`pass_when` alone passes on the first match, `fail_when` alone fails on the first violation, and both
judge the check once `seen` reaches `min_seen`. The [API reference](https://packrat.sh/docs/api#put-pullsnumberchecks)
lists every field and the variables the SQL reads.

A change production can't show declares `{"none": "why"}` instead. Validate a draft before the pull
request exists, then declare it once it has a number:

```
packrat pr checks set --dry-run --file checks.json
packrat pr checks set 482 --file checks.json
```

In a git worktree, write the draft with `packrat pr checks draft --file checks.json`. It keeps the draft
in the repository's `.git` directory, where the plugin's hook reads it and a session's file tools cannot
write.

Packrat runs each check's SQL once to check it. A draft whose SQL fails is refused with what DuckDB
said, and a check that already passes before the deploy is kept with a warning. Declaring again
replaces the list. Once a deploy has shipped the pull request, add a check with `packrat check add`.
The command exits 3 when Packrat doesn't verify the repository. The Packrat plugin for Claude Code
runs both commands for you when Claude opens a pull request.

### check

`packrat check add` adds one check to a deployed pull request, in the shape `packrat pr checks set`
takes, read from stdin:

```
packrat check add --pull 482 < check.json
```

Its window starts now. With no `--app`, the app is the one connected to the `origin` remote, and the
check reads from the deploy that shipped the pull request.

To manage checks:

- `packrat check list` lists the app's checks. Pass `--pull 482` to list only that pull request's checks.
- `packrat check show chk_…` shows a check's full text, and its result once it has run.
- `packrat check close chk_…` cancels a check before it runs.

### queue

A pull request that failed in production, or an issue rated high or critical, waits in a queue for a
coding agent, which claims one at a time, finds out why it failed, and ends it. An issue enters the queue
only when an agent can act on it: one whose fix needs a decision, is someone else's or has nothing to fix
waits for a person. The Packrat plugin for Claude Code works the queue with a loop, which you start in a
terminal tab of its own with `claude --worktree packloop "/packrat:loop"`, and the queue webhook starts an
agent for you. `packrat queue list` ends by saying which of them is running. These are the commands an agent uses:

```
packrat queue list
packrat queue claim --wait --json
packrat queue claim 482
packrat queue claim SHOP-52
packrat queue done 482 --ending fix --fix "#490" --note "The job ran a query for each table. It now reads the rows once."
packrat queue done SHOP-52 --ending archive --note "The import runs at night by design. Nobody waits on it."
packrat queue log
```

- `packrat queue list` lists the pull requests, then the issues, in the queue, each `queued`, `sent`
  (Packrat sent the webhook, and no agent has claimed it yet) or `claimed`, with the agent that claimed it.
- `packrat queue claim` claims the first that waits, so no other agent is handed it. Name a pull request,
  or an issue by its ID, to claim that one: if another agent already has it, the command says so and
  fails. With `--wait`, it asks again each minute until one waits.
- `packrat queue done` reports how it ended, with a note. For a pull request: `fix`, `fixed-already`,
  `excuse`, `replace` or `needs-human`. `excuse` excuses the failed check with the note as its reason,
  and `replace` also asks for the check in `--file`. `fix` and `needs-human` comment on the pull request.
  For an issue: `fix`, `fixed-already` (resolves it), `archive` (nothing is wrong), `replace` (replaces
  its check) or `needs-human`.
- `packrat queue log` prints what agents on this computer claimed and how each ended. The log is a
  text file in the repository's `.git` directory (`.git/packrat/loop.log`), so it is never committed.

#### The queue webhook

Packrat can send a request when an item enters the queue, so an agent starts on it without you. Point it at a Claude Code cloud task's API trigger:

```sh
pbpaste | packrat queue webhook set --format claude-code \
  --url https://api.anthropic.com/v1/claude_code/routines/trig_01ABC/fire --secret-stdin
```

The secret is the task's token, read from stdin so it stays out of your shell's history; at a terminal,
leave out `--secret-stdin` and you're asked for it. `--format json` sends a signed JSON body to any
other receiver instead. Saving sends a test.

```
packrat queue webhook                      # its format, URL and recent deliveries
packrat queue webhook test
packrat queue webhook deliveries dlv_8k2m  # one delivery's request, response and tries
packrat queue webhook resend dlv_8k2m
packrat queue webhook remove
```

### open

`packrat open URL` prints a Packrat page: as markdown when the page has a markdown version, and as
HTML otherwise. You can pass a whole pasted line, such as the last line of a Packrat email, and
`packrat open` reads the first URL in it. A GitHub pull request URL runs `packrat pr show`.

`packrat open` only sends your key to `https://packrat.sh` and its subdomains, and to
`PACKRAT_URL` and `PACKRAT_QUERY_URL` if they're set.

### keys

An agent that runs on a server, where nobody can run `packrat login`, reads `PACKRAT_API_KEY`.
`packrat keys create` makes an API key of your org and shows it once:

```sh
packrat keys create --name "deploy agent"
```

With `--plain` it prints the key alone, so you can set it on your platform without it passing through your
terminal. In Claude Code, run it yourself with `!` so the key stays out of the conversation:

```sh
bld config:set PACKRAT_API_KEY=$(packrat keys create --name "deploy agent" --plain) -a shop
```

The key is made in your name, so it stops working if you leave the org, and the org's keys page lists it,
where you can revoke it. It reads every app in the org. You need your own sign-in from `packrat login`.

### settings

`packrat settings` shows the address Packrat mails you at, which kinds of mail are on, and your time
zone. The morning digest comes only on a morning when something new needs you, at 07:00 in your time
zone. An urgent issue mail comes the moment an issue in an app you can see cannot wait. The weekly quick
fix comes on Monday morning, when Packrat found one small fix worth making in an app.

```
$ packrat settings
Mail goes to     you@example.com
Morning digest   on     a mail on a morning when something new needs you
Urgent issues    on     a mail the moment an issue cannot wait
Weekly quick fix on     a mail on Monday with one small fix worth making
Went well        on     a mail on a quiet morning about your pull requests that worked
Time zone        America/Denver    the morning digest arrives at 07:00 there

Change one with: packrat settings set digest|urgent|quick_fix|went_well on|off, or packrat settings set timezone <zone>
```

To stop one, run `packrat settings set urgent off`, and `on` to start it again. The change is yours
alone: your teammates still get the mail they have on.

Your time zone is UTC until your browser or you set it. To set it, run
`packrat settings set timezone America/Denver` with an IANA name. `--json` outputs the API
response.

Settings belong to you, not to an org, so they need your own sign-in from `packrat login`. With an org's
API key in `PACKRAT_API_KEY`, both commands fail and say so.

### org

`packrat org` shows the org the command reads, and whether Packrat comments on its pull requests: when a
verification changes state, and when an agent fixes a failed one or says it needs a person.

```
$ packrat org
Org             shop (org_abc123def456)
Pull comments   on     a comment on a pull request when its verification changes

Turn them off with: packrat org set pull-comments off
```

To stop the comments, run `packrat org set pull-comments off`, and `on` to start them again. The change
applies to every app in the org and to everyone in it. Packrat still verifies each pull request, and PR
Verifications still shows the result. `--org` picks the org, as for any command, and `--json` outputs
the API response.

### goals

A goal is what a group of pull requests is for, with up to four measures that say whether it works:
reach, success, return and guardrail. `packrat goals` lists the app's goals, the ones a pull request
went live toward in the last 14 days first, marked `◆`:

```
$ packrat goals
=== Goals of colorbook/production

◆ Search finds what a member typed   cb-search · 14 pull requests · last 2026-12-08
    success    59%  target value >= 0.75  moving
    return     —    target value >= 0.3   unread   add: a span attribute search.member_id on SearchController#index
```

`packrat goals show KEY` adds each measure's SQL and weeks, and the pull requests toward the goal with the
outcome each named. `packrat goals add --file goal.json` adds a goal, `packrat goals done|drop KEY --reason`
and `packrat goals reopen KEY` change its status, and `packrat goals measure add|replace` change its
measures. `packrat pr goal NUMBER KEY|none` moves a pull request to another goal. Run `packrat help goals`
for each command.

### feedback

`packrat feedback` reports to the Packrat team that Packrat got in your way: a command that's missing,
broken or unclear, or an idea. It's meant for your coding agent, which writes the report when it hits the
problem, so you don't have to send it on yourself. The description is read from stdin:

```sh
packrat feedback --task "connect the repository" --kind broken --impact worked_around \
  --about "packrat status --wait" <<'EOF'
packrat status --wait timed out after 5 minutes, but packrat apps showed data arriving.
EOF
```

`--kind` is `missing`, `broken`, `confusing` or `idea`, and `--impact` is `blocked`, `worked_around` or
`friction`. Packrat mails the report to the team, who reply to the email you signed in with. A key sends at
most ten reports an hour.

### sql

`packrat sql` runs a SQL query against an app:

```
packrat sql "select count(*) from packrat_spans(since := current_date)"
```

You can also pass the query with `-f FILE`, or on stdin. Rows are printed to stdout as NDJSON, and a
summary line with the app that answered is printed to stderr. Pass `--quiet` to skip the summary
line. For the tables and macros you can query, see the [API reference](https://packrat.sh/docs/api).

### apps

`packrat apps` lists the apps that have sent data to Packrat:

```
$ packrat apps
APP                  LAST DATA     REPOSITORY  SENT BY              HOSTS
shop/production      now           acme/shop   packrat-rails 0.7.0  3  shop-web-659fdf7bc8-mbkr7
shop/development     3 hours ago   acme/shop   packrat-rails 0.7.0  1  danas-macbook.local
shopapp/production   22 hours ago  none*       packrat-rails 0.7.0  1  danas-macbook.local
```

SENT BY is the library that sent the app's latest data. HOSTS is how many hosts sent data in the app's
last day, and the latest of them. A laptop's name in HOSTS means the app came from a command run on that
laptop, such as `RAILS_ENV=production bin/rails assets:precompile` before packrat-rails 0.4.4.

A production app marked `none*` sends data, but Packrat can't verify its pull requests until you run
`packrat setup --app <service>` in its repository.

If you don't recognize an app, it's usually one of yours reporting under a different name, such as
an unset service name or an unexpected environment.

### apps delete

`packrat apps delete` deletes an app you don't need: its data, its files, its issues and its checks.
You can't undo it, and anyone who can see the app can delete it.

```
$ packrat apps delete shopapp/production
This deletes shopapp/production: its data, files, issues and checks. You can't undo it.
Type shopapp/production to confirm: shopapp/production
Deleting shopapp/production. Its data and files are gone in about a minute.
```

- `--all-envs` deletes every environment of a service: `packrat apps delete shopapp --all-envs`.
- `--yes` skips the question. With nobody at a terminal, such as a coding agent, you must pass it.
- An app that still sends data comes back with its next request, so stop what sends it first. Packrat
  refuses to delete an app that sent data in the last hour unless you pass `--force`.

### status

`packrat status` shows what Packrat receives from an app: each signal, the sources that send it, and
whether Packrat keeps it.

```
$ packrat status --app colorbook/production
packrat status  colorbook/production

  SIGNAL          SOURCE           KEPT  LAST DATA
  Exceptions      Sentry           yes   2 minutes ago
                  OpenTelemetry    no    2 minutes ago
  Traces          Sentry           yes   now
                  Datadog          no    3 minutes ago
  Logs            Datadog          yes   4 minutes ago
                  OpenTelemetry    yes   now
  Browser events  packrat-rails    yes   6 minutes ago

  Packrat keeps the first source of exceptions and of traces.
  To use a different source, ask us to switch it.

3 of 3 signals are connected.

  Hosts
  HOST                       SENT BY              COMMAND  LAST DATA
  colorbook-web-6d9f8-x2k4p  packrat-rails 0.7.0  puma     now

  Settings at boot on colorbook-web-6d9f8-x2k4p (puma, 3 hours ago)
  service.name  colorbook   (OTEL_SERVICE_NAME)
  environment   production  (RAILS_ENV)
```

- `--app` names the app, as `SERVICE/ENV` from `packrat apps`. Without it, `status` shows every app
  your key opens, one after another.
- A signal is connected when it has a source. A source that hasn't sent anything yet, such as
  packrat-rails before the app's first exception, shows `no exceptions yet` in LAST DATA.
- **Browser events** are what your pages' browsers send: page views, clicks, JavaScript errors and the
  page's requests. The row appears once a browser has sent something, and isn't counted as a signal:
  a page loaded with `curl` runs no JavaScript, so setup never waits for it.
- `no` in the KEPT column means a source sends the signal, but Packrat doesn't store it, because the
  app already keeps that signal from another source. Logs, metrics and all browser data are kept
  from every source.
- Times are accurate to the minute. Anything under two minutes is shown as "now".
- `--wait` checks every 3 seconds until new data arrives, for up to 5 minutes. Use it during setup,
  before or after you start your app and load a page: data that arrived in the last 2 minutes ends
  the wait at once. Without `--app`, it waits for any app to send data, including one Packrat hasn't
  seen before, and then shows that app. After the first
  data arrives, it waits up to 15 more seconds for traces and logs to both report.
- **Hosts** lists each host that sent the app data, most recent first. With packrat-rails 0.7.0 or later,
  the settings the gem started with on the latest host follow, each with where its value came from:
  read them when an app reports under a name or an environment you didn't expect.
- `--json` outputs the API response, described in the [API reference](https://packrat.sh/docs/api#get-status).
  Without `--app`, a key that opens several apps outputs a JSON array with one response for each app.

`packrat status` exits with:

- `0` if data arrived in the last hour.
- `1` if no data arrived in the last hour (for any one of the apps, without `--app`), a kept source stopped while another source still sends
  the same signal, `--wait` timed out, or the API rejected the request.
- `2` for a usage error or a missing key.

### Network requests

Commands that query Packrat send only your API key, in the `Authorization` header, the app name, and
the CLI's version, in the `User-Agent` header. When a coding agent runs the CLI, the `User-Agent` also
names the agent, from `AI_AGENT` (or `CLAUDECODE` in Claude Code), for example
`packrat-cli/0.1.1 claude-code/2.1.310`, so Packrat can tell you that your agent reached it. They
never print your key. `packrat update` asks
GitHub for the newest release and sends no key. To use a different API host, set `PACKRAT_QUERY_URL`. To use a different
site host (for `login` and `open`), set `PACKRAT_URL`.

## Set up a project

Run `packrat setup` in a checkout of your app. It does each step it can, shows how far the others
have come, and names the next one. Run it again at any time, and on each teammate's machine.

```
$ packrat setup

✓ Signed in       dana@example.com
✓ Repository      acme/shop (from origin)
✓ Platform        Ruby on Rails 8.1.1 (from Gemfile.lock)
✓ GitHub          Packrat can read acme/shop
✓ Plugin          packrat@packrat is installed in Claude Code
✓ Data            Receiving from shop/development
✓ Pull request    #1, 2 checks declared
◷ PR Verification Waiting for a production deploy that ships #1.

Next: merge #1 and deploy to production. Its checks start when the deploy goes live.
```

- **Signed in:** it signs you in first if you aren't.
- **Platform:** setup sets up Rails 7.1 and later. On an older Rails, or an app that is not Rails, it
  stops here and connects nothing. `packrat-rails` uses OpenTelemetry's Rails instrumentation, which
  needs Rails 7.1: upgrade the app, then run `packrat setup` again. For another stack, send
  OpenTelemetry as the [quickstart](https://packrat.sh/docs/quickstart) describes.
- **GitHub:** it waits for Enter, then opens GitHub for you to approve Packrat for the repository.
  Packrat reads code and comments on pull requests.
- **App:** when Packrat already receives data from apps that have no repository, setup connects the
  repository to the one this checkout is. It's the app whose name matches the one `config/application.rb`
  gives it (`module Shop` is `shop`), the one `--app` names, or the one you pick from a list. `--new`
  says the repository is a new app. With nobody at the keyboard and no name to match, setup stops here
  and names the apps.
- **Plugin:** it asks, then installs the Packrat plugin in Claude Code.
- **Pull request:** it offers to start Claude Code, which adds `packrat-rails` to the app and opens
  the setup pull request. `packrat pr checks setup` writes that pull request's three checks: after
  the deploy, Packrat receives request traces, log lines and page views from the app.
- **PR Verification:** after you merge and deploy to production, Packrat runs the checks and
  comments on the pull request. The row counts the checks that passed, and `packrat pr show`
  lists each one. Setup is complete when they all pass.

Setup changes nothing outside the project unless you say yes. It waits for Enter before it opens
your browser, and asks before it installs the plugin or starts Claude Code.

- `--yes` (or `-y`) answers yes to every question.
- `--app <app>` connects the repository to that app, and `--new` sets it up as a new app.
- `--no-browser` prints the GitHub page instead of opening a browser.
- `--no-claude` prints the Claude Code command instead of offering to start it.

When nobody is at the keyboard, `packrat setup` asks nothing: without `--yes` it installs nothing,
and when GitHub needs your approval it prints the page, says to run it again, and exits.

`packrat setup` tells Packrat how far it got, so that Packrat can see where setup stops: the name and
mark of each row, the text of each row that isn't done, and the last error. It sends this before it
waits for you and when it exits. Each request from one run carries the same `Packrat-Setup-Run`
header, and so does each request from the Claude Code session it starts, through `PACKRAT_SETUP_RUN`.

`packrat setup detect` and `packrat setup plan` scan a project and suggest how to send its data to
Packrat. Ruby on Rails is the only supported stack.

`detect` reports what the project uses now: the stack, observability gems and their configuration,
agents and collectors, browser SDKs, and the names of environment variables. `plan` uses those
results to choose one route for each signal. Neither command changes anything.

### setup detect

```
$ packrat setup detect
packrat setup detect  shop  Rails 8.1.1, Ruby 3.3.8

  SIGNAL      FOUND
  Exceptions  Sentry
  Traces      OpenTelemetry
  Logs        none
  Replays     Sentry browser
```

FOUND lists each vendor in the project that sends the signal in production, including vendors that
Packrat can't receive from, such as New Relic. `none` means nothing sends the signal.

- `PATH` is the directory to scan. It defaults to the current directory.
- `--verbose` (`-v`) shows everything that was found: each vendor, the file and line that configures
  it, its gems, agents and browser SDKs, and the names of environment variables.
- `--json` outputs the full results as a JSON document.
- `--host` also checks the machine running the command, and shows the results under "This machine,
  not production". It's off by default, because that machine is usually a laptop.

`packrat setup detect` exits with `0` when the scan completes, `1` when the path can't be read, and
`2` for a usage error.

### setup plan

```
$ packrat setup plan
packrat setup plan  shop  Rails 8.1.1, Ruby 3.3.8

  SIGNAL      SOURCE          INSTALLED  STEP
  Exceptions  Sentry          ✓          dual-ship to Packrat
  Traces      OpenTelemetry   ✓          dual-ship to Packrat
  Logs        OpenTelemetry              add the OpenTelemetry logs gems
  Replays     Sentry browser  ✓          copy to Packrat with a DSN

Add --app service/env to detect if Packrat is receiving data from each signal.
```

- SOURCE is where Packrat will receive the signal from. The names match the ones `packrat status`
  shows.
- INSTALLED has a check mark if the project already includes that source.
- With the `packrat-rails` gem, SOURCE is `packrat-rails` for exceptions, traces and logs, and STEP is
  `none: packrat-rails sends it`. The gem sends them to Packrat itself. Exceptions show
  `packrat-rails + Sentry` when Sentry is configured too.
- STEP is what setup would do. "Dual-ship" means the source keeps sending to its current vendor and
  also sends to Packrat.
- A note below the table explains when the usual route wasn't chosen, or why a signal has no route.
- `--verbose` (`-v`) shows the reason for each step. `--json` outputs the plan as JSON.
- `plan` takes the same `PATH` as `detect`, but has no `--host` option.

A project's files can't show where a source sends its data, because that address is usually set in
a production environment variable, and `plan` never reads variable values. So a project that already
sends to Packrat gets the same steps. To skip signals that Packrat already receives, pass
`--app SERVICE/ENV`. `plan` then checks with Packrat, as `packrat status` does:

```
$ packrat setup plan --app colorbook/production
packrat setup plan  colorbook  Rails 8.0.2, Ruby 3.3.6

  SIGNAL      SOURCE                         INSTALLED  STEP
  Exceptions  OpenTelemetry                  ✓          none: Packrat receives it
  Traces      OpenTelemetry, Sentry browser  ✓          none: Packrat receives it
  Logs        OpenTelemetry                  ✓          none: Packrat receives it
  Replays     Sentry browser                 ✓          none: Packrat receives it

Nothing to do. Packrat already receives 4 signals.
```

With `--app`, SOURCE is the source that sends the signal now. This can differ from what the project
files suggest: an app keeps its exceptions and traces from the first source that sent them, so
Packrat wouldn't keep data from a second source.

`packrat setup plan` exits with `0` when it produces a plan, `1` when the project isn't a supported
stack or the path can't be read, and `2` for a usage error.

## What detect reads

`detect` is read-only. It doesn't write files or make network requests, and it never reads the value
of an environment variable from a file. Without `--host`, it opens no sockets. The test
`internal/detect/nonetwork_test.go` enforces this.

With `--host`, it also checks three things on the machine:

- whether `/etc/datadog-agent/datadog.yaml` or `/opt/datadog-agent` exists
  (`C:\ProgramData\Datadog\datadog.yaml` on Windows);
- whether something accepts a TCP connection on `localhost:8126`, the port of the Datadog trace
  Agent. It opens the connection and closes it without sending any data. This is the only socket
  `detect` ever opens;
- whether `DD_AGENT_HOST` or `OTEL_EXPORTER_OTLP_ENDPOINT` is set in the environment. Only the name
  is recorded.

It reads these files:

- `Gemfile.lock`, `Gemfile` and `.ruby-version`, for the stack and the gems.
- `config/application.rb`, `config/environments/*.rb`, `config/initializers/*.rb`, and the Ruby
  files under `lib` and `app/lib`, for the line that configures each vendor.
- `Procfile`, `Dockerfile*`, `docker-compose*.yml`, `compose*.yml`, `config/deploy.yml`, `app.json`,
  `fly.toml`, `heroku.yml`, `.buildpacks`, `.github/workflows/*.yml`, `bin/*`, `datadog/*`, and everything under
  `k8s`, `kubernetes`, `deploy`, `helm` and `charts`, for an agent or a collector.
- `config/importmap.rb`, `package.json`, `app/javascript/**` and `app/views/**`, for browser SDKs.
- `.env`, `.env.*`, `.env_*`, `.env-*` and the deploy files above, for the **names** of environment variables.

It never reads or prints:

- The value of an environment variable. `detect` keeps the text before the first `=` or `:` and
  ignores the rest. It keeps a name only if it begins with `DD_`, `DATADOG_`,
  `SENTRY_`, `NEW_RELIC_`, `OTEL_`, `HONEYBADGER_`, `BUGSNAG_`, `ROLLBAR_`, `SCOUT_`, `APPSIGNAL_`,
  `ELASTIC_APM_`, `POSTHOG_` or `PACKRAT_`.
- A line of an env file or a deploy file. Evidence from these files is only the path and the line
  number.
- A symlink, a file over 2 MB, or anything under `.git`, `node_modules`, `vendor/bundle`, `tmp`,
  `log`, `storage`, `public/assets` and `public/packs`.

The test `internal/detect/canary_test.go` enforces this. It puts a marker value in each of these files
in `testdata/canary`, and fails if the marker appears in the output.

## The JSON

### The detect document

`packrat setup detect --json` outputs one document with the schema `packrat.detect/1`. Removing or
renaming a key, or changing what a value means, changes the schema name. Two runs on the same files
produce identical output. Lists are never `null`; an empty list is `[]`.

```json
{
  "schema": "packrat.detect/1",
  "path": "/Users/x/shop",
  "stack": { "name": "rails", "version": "8.1.1", "ruby": "3.3.8", "evidence": [] },
  "sdks": [],
  "agents": [],
  "browser": [],
  "env_names": [],
  "host": null,
  "notes": []
}
```

| Key | Meaning |
|---|---|
| `schema` | Always `packrat.detect/1`. |
| `path` | The absolute path that was read. |
| `stack` | The framework, or `null` when the repository is not a supported stack. `name` is `rails`. `version` and `ruby` are empty strings when they are not known. |
| `sdks` | One entry for each observability gem. Sorted by `vendor`, then `gem`. |
| `agents` | One entry for each agent or collector that the repository starts or configures. Sorted by `vendor`. |
| `browser` | One entry for each browser SDK. Sorted by `vendor`. |
| `env_names` | Names of environment variables, sorted by `name`. Never a value. |
| `host` | `null` without `--host`. |
| `notes` | Sentences about the detection as a whole, such as a missing `Gemfile.lock`. |

**Evidence.** Every fact has `evidence`: a list of `{ "path", "line", "text" }`, sorted by `path`,
then `line`. `path` is relative to the directory that was read and uses `/` on every operating system.
`line` starts at 1; it is `0` when the evidence is that the file exists. `text` is the trimmed line,
cut to 200 bytes. It is empty for an env file or a deploy file, and for an agent it is only the
pattern that matched.

**An entry of `sdks`.**

| Key | Meaning |
|---|---|
| `vendor` | For example `Sentry`, `Datadog`, `OpenTelemetry`. Logging gems have the vendor `logging`. |
| `gem`, `version` | The gem and its locked version. `version` is empty when there is no `Gemfile.lock`. |
| `direct` | `true` when the gem is in the `DEPENDENCIES` of the lockfile. `false` for a dependency of another gem. |
| `groups` | The Gemfile groups of the gem. Empty means every group. A gem with only `development` and `test` does not load in production and picks no route. |
| `configured` | `true` when a config file configures the vendor. |
| `provides` | What the gem can send: `exceptions`, `traces`, `logs`, `logs shape`, `product analytics`. |
| `notes` | Short facts, such as `traces off` or `gem present, no configure call found`. |

**An entry of `agents`** has `vendor` and `evidence`.

**An entry of `browser`** has `vendor`, `package` (empty when the SDK is loaded by a script tag),
`replays` (`true` when session replay is on) and `evidence`.

**An entry of `env_names`** has `name` and `files`, the sorted paths that name it.

**`host`**, with `--host`.

| Key | Meaning |
|---|---|
| `agent_paths` | The Datadog Agent paths that exist on this machine. |
| `trace_listener` | `true` when something accepts a connection on `localhost:8126`. |
| `env_set` | Which of `DD_AGENT_HOST` and `OTEL_EXPORTER_OTLP_ENDPOINT` have a value. Names only. |
| `notes` | Problems during the probe. |

### The plan document

`packrat setup plan --json` outputs one document with the schema `packrat.plan/1`.

```json
{
  "schema": "packrat.plan/1",
  "path": "/Users/x/shop",
  "app": null,
  "stack": { "name": "rails", "version": "8.1.1", "ruby": "3.3.8", "evidence": [] },
  "steps": [
    { "name": "exceptions", "source": "Sentry", "installed": true, "step": "dual-ship to Packrat",
      "route": "Sentry copy", "state": "route",
      "reason": "sentry-ruby sends; Packrat takes the same envelope", "blocked": [], "arrives": false }
  ],
  "notes": []
}
```

`steps` always has four entries, in the order `exceptions`, `traces`, `logs`, `replays`.

| Key | Meaning |
|---|---|
| `name` | `exceptions`, `traces`, `logs` or `replays`. |
| `source` | What Packrat will receive the signal from: `packrat-rails`, `packrat-rails + Sentry`, `Sentry`, `Datadog`, `OpenTelemetry`, `Sentry browser`, or `none`. |
| `installed` | `true` when the repository has that source now. |
| `step` | What setup would do, as the table prints it. |
| `route` | The rule's name for the way in. One of the routes below. |
| `state` | `route`: setup can add this route. `already`: the repository already sends this way. Setup adds Packrat as a second destination, or does nothing when the route is `packrat-rails`. `later`: not offered yet; no rule gives this state today. `unsupported`: there is no route. |
| `reason` | One sentence that says why. |
| `blocked` | Routes that would normally be chosen, each with the reason why not. |
| `arrives` | `true` when Packrat already keeps the signal for the app of `--app`. Always `false` without `--app`. |

`app` is the app of `--app`, or `null`.

| Signal | Routes |
|---|---|
| `exceptions` | `packrat-rails`, `Sentry copy`, `Datadog Agent copy`, `OpenTelemetry exceptions (Rails.error)` |
| `traces` | `packrat-rails`, `Datadog Agent copy`, `OpenTelemetry`, `OpenTelemetry (Rails)` |
| `logs` | `packrat-rails`, `Datadog Agent copy`, `OpenTelemetry logs` |
| `replays` | `Sentry browser copy`, `Sentry browser SDK pointed at Packrat`, `none` |

## Development

```
make build    # bin/packrat
make check    # gofmt, vet, staticcheck, golangci-lint, tests
```

`make release-dry` runs [GoReleaser](https://goreleaser.com) with `.goreleaser.yaml` in snapshot
mode. It builds the five release binaries, their archives and `checksums.txt` in `dist/`, without
publishing anything or creating a tag. The first run compiles GoReleaser, which takes a few minutes.

Each directory in `testdata/` is a small repository that tests one behavior. The expected `detect` and
`plan` output for each is in `internal/detect/testdata/golden/`. To regenerate those files, run
`UPDATE=1 go test ./internal/detect -run Golden`, and review the diff before you commit it.

## The corpus

The detection rules are tuned against nine real Rails repositories. `corpus/repos.txt` lists them, each
pinned to a commit. `corpus/expected/` holds the expected `detect` and `plan` JSON for each, and
`corpus/NOTES.md` describes what each repository taught us.

```
make corpus                                       # clone the public ones into corpus/src (2 GB)
go test ./internal/detect -run Corpus -v           # compare each with its expected file
UPDATE=1 go test ./internal/detect -run Corpus     # rewrite the expected files
```

`make corpus` is the only command here that uses the network. The test skips any repository that
isn't cloned, so it does nothing in CI.

Go 1.26, standard library only.
