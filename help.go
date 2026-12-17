package main

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
)

// version is set when a release is linked (-X main.version=…), which only a package variable can
// take; nothing else writes it. A local build says dev.
var version = "dev"

const tagline = "CLI to interact with Packrat"

// A topic groups commands that share a first word, as `heroku help apps` does.
type topic struct{ summary string }

type command struct {
	summary     string
	usage       string
	args        [][2]string
	flags       [][2]string
	description string
	examples    []string
}

func topics() map[string]topic {
	return map[string]topic{
		"auth":  {summary: "manage your Packrat sign-in"},
		"check": {summary: "schedule checks that verify a change in production"},
		"goals": {summary: "see what an app's pull requests are for, and whether it is working"},
		"keys":  {summary: "make API keys for agents that run where nobody can sign in"},
		"pr":    {summary: "see how pull requests performed in production, and archive their verification"},
		"queue": {summary: "work the failed pull requests and urgent issues, one at a time"},
	}
}

func commands() map[string]command {
	return map[string]command{
		"apps": {
			summary: "list your apps",
			usage:   "packrat apps [--json]",
			flags:   [][2]string{{"--json", "output the API response as JSON"}},
			description: "Lists each app that has sent data to Packrat, in every org you belong to, with the time of\n" +
				"its most recent data and its GitHub repository. An app is a service name and an environment.\n" +
				"A production app marked none* has no repository, so Packrat can't verify its pull requests: run\n" +
				"packrat setup --app <service> in its repository to connect it. If you don't recognize an app,\n" +
				"it's usually one of yours reporting under a different service name or environment.\n\n" +
				"SENT BY is the library that sent the app's latest data, such as packrat-rails 0.6.3. HOSTS is how\n" +
				"many hosts sent data in the app's last day, and the latest of them: a laptop's name there means\n" +
				"the app came from a command run on that laptop. packrat status --app lists each host, and the\n" +
				"settings packrat-rails started with there.\n\n" +
				"packrat apps delete deletes an app you don't need.",
			examples: []string{"packrat apps"},
		},
		"apps delete": {
			summary: "delete an app and everything Packrat keeps for it",
			usage:   "packrat apps delete SERVICE/ENV [--yes] [--force]\n  $ packrat apps delete SERVICE --all-envs [--yes] [--force]",
			args:    [][2]string{{"SERVICE/ENV", "the app to delete, as packrat apps lists it; with --all-envs, a service"}},
			flags: [][2]string{{"--all-envs", "delete every environment of the service"},
				{"-y, --yes", "delete without asking you to type the name"},
				{"--force", "delete an app that sent data in the last hour"},
				{"--json", "output the API response as JSON"}},
			description: "Deletes the app's data, its files, its issues and its checks. You can't undo it. Anyone who can\n" +
				"see the app can delete it.\n\n" +
				"An app that still sends data comes back with its next request, so stop what sends it first.\n" +
				"Packrat refuses to delete an app that sent data in the last hour unless you pass --force.\n\n" +
				"It asks you to type the name back. With nobody at a terminal, pass --yes.",
			examples: []string{"packrat apps delete shop/staging", "packrat apps delete shop --all-envs --yes"},
		},
		"auth status": {
			summary: "show the key that commands use, and the orgs it opens",
			usage:   "packrat auth status",
			description: "Commands use PACKRAT_API_KEY if it's set. Otherwise, they use the key from packrat login, which\n" +
				"opens every org you belong to. The org marked * is the one commands read in this directory.",
			examples: []string{"packrat auth status"},
		},
		"setup": {
			summary: "set up Packrat for the repository you're in",
			usage:   "packrat setup [--app APP | --new] [--yes] [--no-browser] [--no-claude]",
			flags: [][2]string{{"--app=<value>", "connect the repository to this app, one Packrat receives data from that has no repository"},
				{"--new", "set the repository up as a new app, not one Packrat already receives data from"},
				{"-y, --yes", "answer yes to every question: open the browser, install the plugin, start Claude Code"},
				{"--no-browser", "print the GitHub page instead of opening a browser"},
				{"--no-claude", "print the Claude Code command instead of offering to start it"}},
			description: "Does each step it can, shows how far the others have come, and names the next one. It signs\n" +
				"you in, asks GitHub to let Packrat read the repository, installs the Claude Code plugin, and then\n" +
				"follows the setup pull request to its deploy and its checks. Run it again at any time, and on\n" +
				"each teammate's machine.\n\n" +
				"When Packrat already receives data from apps with no repository, setup connects the one whose name\n" +
				"config/application.rb gives, or asks which one it is. With nobody to ask, it stops and names them:\n" +
				"run it again with --app or --new.\n\n" +
				"packrat setup detect and packrat setup plan read a project without sending anything.",
			examples: []string{"packrat setup", "packrat setup --no-browser", "packrat setup --app shop"},
		},
		"setup detect": {
			summary: "scan a project for existing observability tools",
			usage:   "packrat setup detect [PATH] [-v] [--json] [--host]",
			args:    [][2]string{{"PATH", "directory to scan (default: the current directory)"}},
			flags: [][2]string{
				{"-v, --verbose", "show where each result was found"},
				{"--json", "output the full results as JSON"},
				{"--host", "also check this machine for a Datadog Agent (opens one local socket)"},
			},
			description: "Reads files only. It doesn't write files or make network requests. Supports Ruby on Rails.",
			examples:    []string{"packrat setup detect", "packrat setup detect ~/projects/shop --verbose"},
		},
		"login": {
			summary: "sign in to Packrat in your browser",
			usage:   "packrat login [--no-browser]",
			flags:   [][2]string{{"--no-browser", "print the sign-in URL and code instead of opening a browser"}},
			description: "Shows a code, then opens your browser when you press Enter. Creates an API key for you on\n" +
				"this machine, which opens every org you belong to. The key is stored in the macOS Keychain, or\n" +
				"in ~/.config/packrat/credentials.json on other platforms. Each of your orgs lists it on its API\n" +
				"keys page, where you can revoke it. It stops working after 90 days unused.",
			examples: []string{"packrat login"},
		},
		"logout": {
			summary:     "sign out and revoke this machine's key",
			usage:       "packrat logout",
			description: "Doesn't affect PACKRAT_API_KEY.",
			examples:    []string{"packrat logout"},
		},
		"update": {
			summary: "update packrat to the newest release",
			usage:   "packrat update",
			description: "Downloads the newest release from GitHub, checks it against the release's checksums.txt, and\n" +
				"replaces this packrat with it. Packrat tells you when a newer release is out, at most once a\n" +
				"day, after a command that asks it something. Set PACKRAT_NO_UPDATE_NOTICE=1 to stop the notice.",
			examples: []string{"packrat update"},
		},
		"keys create": {
			summary: "make an API key of your org for an agent",
			usage:   "packrat keys create --name NAME [--plain]",
			flags: [][2]string{
				{"--name=<value>", "what the key is for; the org's keys page lists keys by name"},
				{"--plain", "print only the key, to set it on a platform with $(…)"},
			},
			description: "Makes an API key of your org in your name, for an agent that runs where nobody can run packrat\n" +
				"login. The agent reads it from PACKRAT_API_KEY. The key is shown once. It reads every app in the\n" +
				"org, and stops working if you leave the org. Needs your own sign-in from packrat login.\n\n" +
				"With --plain, put the command inside $(…) so the key goes to your platform's config without\n" +
				"passing through your terminal. In Claude Code, run it yourself with ! so the key stays out of\n" +
				"the conversation.",
			examples: []string{
				"packrat keys create --name \"deploy agent\"",
				"bld config:set PACKRAT_API_KEY=$(packrat keys create --name \"deploy agent\" --plain) -a shop",
			},
		},
		"settings": {
			summary: "see where Packrat mails you, which kinds of mail are on, and your time zone",
			usage:   "packrat settings [--json]",
			flags:   [][2]string{{"--json", "output the API response as JSON"}},
			description: "Shows the address Packrat mails you at, which kinds of mail are on, and your time zone. The\n" +
				"morning digest comes only on a morning when something new needs you, at 07:00 in your time zone.\n" +
				"An urgent issue mail comes the moment an issue in an app you can see cannot wait. The weekly\n" +
				"quick fix comes on Monday morning, when Packrat found one small fix worth making in an app.\n\n" +
				"Settings are yours, not your org's, so they need your own sign-in from packrat login. An org's\n" +
				"API key can't read or change them. To change one, run packrat settings set.",
			examples: []string{"packrat settings", "packrat settings --json"},
		},
		"settings set": {
			summary: "turn a kind of mail on or off, or set your time zone",
			usage:   "packrat settings set digest|urgent|quick_fix|went_well on|off [--json]\n  packrat settings set timezone <zone> [--json]",
			args: [][2]string{{"digest on|off", "the morning digest: a mail on a morning when something new needs you"},
				{"urgent on|off", "urgent issues: a mail the moment an issue cannot wait"},
				{"quick_fix on|off", "the weekly quick fix: a mail on Monday with one small fix worth making"},
				{"went_well on|off", "went well: a mail on a quiet morning about your pull requests that worked"},
				{"timezone <zone>", "your time zone, as an IANA name such as America/Denver: the digest arrives at 07:00 there"}},
			flags: [][2]string{{"--json", "output the API response as JSON"}},
			description: "Changes the setting for you alone. Your teammates still get the mail they have on. Needs your\n" +
				"own sign-in from packrat login.",
			examples: []string{"packrat settings set urgent off", "packrat settings set digest on", "packrat settings set timezone America/Denver"},
		},
		"org": {
			summary: "see whether Packrat comments on your org's pull requests",
			usage:   "packrat org [--json]",
			flags:   [][2]string{{"--json", "output the API response as JSON"}},
			description: "Shows the org the command reads, and whether Packrat comments on its pull requests: when a\n" +
				"verification changes state, and when an agent fixes a failed one or says it needs a person. To\n" +
				"change it, run packrat org set.",
			examples: []string{"packrat org", "packrat org --org org_abc123def456"},
		},
		"org set": {
			summary: "turn Packrat's comments on pull requests on or off",
			usage:   "packrat org set pull-comments on|off [--json]",
			args:    [][2]string{{"pull-comments on|off", "on, for a comment when a pull request's verification changes, or off, for none"}},
			flags:   [][2]string{{"--json", "output the API response as JSON"}},
			description: "Changes the setting for every app in the org, and for everyone in it. Packrat still verifies each\n" +
				"pull request, and PR Verifications still shows the result.",
			examples: []string{"packrat org set pull-comments off", "packrat org set pull-comments on"},
		},
		"feedback": {
			summary: "report to the Packrat team what Packrat got in your way",
			usage:   "packrat feedback --task TASK --kind KIND --impact IMPACT [--about NAME] [--app APP] < DESCRIPTION",
			flags: [][2]string{
				{"--task=<value>", "a short phrase naming what you were asked to do"},
				{"--kind=<value>", "missing, broken, confusing or idea"},
				{"--impact=<value>", "blocked, worked_around (you finished another way) or friction"},
				{"--about=<value>", "the command or page the report is about, such as \"packrat setup\""},
				{"--app=<value>", "the app the report is about (default: the app connected to this checkout's repository, if any)"},
			},
			description: "Reads the description from stdin: what you ran, the error or answer you got, what you expected,\n" +
				"and a fix if you have one. Packrat mails it to the Packrat team, who reply to the person signed in.\n" +
				"Send one report a task, and only when Packrat was missing a command, failed, or got in your way:\n" +
				"not to report progress, not when the task went well, and never with a key, password or token.\n" +
				"A kind of missing means no command could do it, broken that a command failed or answered wrongly,\n" +
				"and confusing that a command, message or page was unclear.",
			examples: []string{
				"packrat feedback --task \"connect the repository\" --kind broken --impact worked_around \\\n" +
					"    --about \"packrat status --wait\" <<'EOF'\n" +
					"  packrat status --wait timed out after 5 minutes, but packrat apps showed shop/development receiving\n" +
					"  data. The repository was not connected; the message should say so.\n" +
					"  EOF",
			},
		},
		"open": {
			summary: "read a Packrat page",
			usage:   "packrat open URL",
			args:    [][2]string{{"URL", "a Packrat URL, or a pasted line that contains one"}},
			description: "Prints the page as markdown when it has a markdown version, and as HTML otherwise. Your key is\n" +
				"only sent to packrat.sh and its subdomains. A GitHub pull request URL runs packrat pr show, and an\n" +
				"issue's page runs packrat issues show.",
			examples: []string{
				"packrat open https://query.packrat.sh/reports/rep_5k2m9x0qv7ha",
				"packrat open 'curl -sS https://query.packrat.sh/reports/rep_5k2m9x0qv7ha -H …'",
			},
		},
		"setup plan": {
			summary: "suggest how to send each signal to Packrat",
			usage:   "packrat setup plan [PATH] [--app SERVICE/ENV] [-v] [--json]",
			args:    [][2]string{{"PATH", "directory to scan (default: the current directory)"}},
			flags: [][2]string{
				{"--app=<value>", "skip signals that Packrat already receives for this app"},
				{"-v, --verbose", "show the reason for each step"},
				{"--json", "output the plan as JSON"},
			},
			description: "Doesn't make network requests, unless you pass --app.",
			examples:    []string{"packrat setup plan", "packrat setup plan --app shop/production"},
		},
		"issues": {
			summary: "list the issues an app's errors are grouped into",
			usage:   "packrat issues [--app SERVICE] [--status STATUS] [--kind KIND] [--sort SORT] [--json]",
			flags: [][2]string{
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"},
				{"--status=<value>", "unresolved (default), resolved, archived or all"},
				{"--kind=<value>", "error or detected (default: both)"},
				{"--sort=<value>", "priority (default), date, freq, new or user"},
				{"--period=<value>", "how far back to count events, such as 24h or 14d (default: 14d)"},
				{"--limit=<value>", "1 to 100 (default: 25)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Lists the app's issues in the order of its Issues page: the analyst's severity first, then how\n" +
				"many events and people each reaches. An issue marked AI is one the analyst raised from the data\n" +
				"rather than an exception. To read one, run packrat issues show. To change one, run packrat issues\n" +
				"resolve, archive, reopen or priority. Exits 3 when no app is connected to this checkout's\n" +
				"repository: run packrat setup.",
			examples: []string{"packrat issues", "packrat issues --kind detected --json"},
		},
		"issues show": {
			summary: "show one issue and its latest event",
			usage:   "packrat issues show ID [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "issue ID, such as SHOP-41"}},
			flags: [][2]string{
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Shows the issue's status, severity, counts and summary, and its timeline newest first: each\n" +
				"resolve, archive and reopen with who made it and the reason they gave. For an error, it also\n" +
				"shows the latest event's exception and in-app frames, and the commonest value of each tag. For\n" +
				"an AI-detected issue, it lists the errors under it, its check, and the three newest updates in\n" +
				"full. --json has every update in full.",
			examples: []string{"packrat issues show SHOP-41", "packrat issues show SHOP-41 --json"},
		},
		"issues resolve": {
			summary: "resolve an issue",
			usage:   "packrat issues resolve ID [--reason TEXT] [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "issue ID, such as SHOP-41, from packrat issues"}},
			flags: [][2]string{
				{"--reason=<value>", "why, shown on the issue's timeline to your team and read by Packrat"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Resolves the issue, as Resolve on the Issues page does: it says the problem is fixed. Resolving an\n" +
				"AI-detected issue resolves the errors under it, and its check keeps running: a run that fails\n" +
				"reopens it as regressed, and the answer warns you when the check failed on its last run. If the\n" +
				"issue describes how the app should behave, archive it with --until forever instead. If its check\n" +
				"measures the wrong thing, replace the check (packrat check replace). Give a reason when it is fixed\n" +
				"in a way the data can't show: Packrat reads it.",
			examples: []string{"packrat issues resolve SHOP-41", `packrat issues resolve SHOP-41 --reason "Fixed by the cache warmer rerun; no deploy shipped it."`},
		},
		"issues archive": {
			summary: "archive an issue",
			usage:   "packrat issues archive ID [--until escalating|forever] [--reason TEXT] [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "issue ID, such as SHOP-41, from packrat issues"}},
			flags: [][2]string{
				{"--until=<value>", "escalating (default): it comes back if it escalates; forever: it never does"},
				{"--reason=<value>", "why, shown on the issue's timeline to your team and read by Packrat"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Archives the issue, as Archive on the Issues page does. Archive an issue that is normal for this\n" +
				"app; resolve one that is fixed.",
			examples: []string{"packrat issues archive SHOP-41", `packrat issues archive SHOP-41 --until forever --reason "Bots probing old URLs."`},
		},
		"issues seen": {
			summary: "mark an issue seen, as opening it in Claude Code does",
			usage:   "packrat issues seen ID|--all [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "issue ID, such as SHOP-41, from packrat issues"}},
			flags: [][2]string{{"--all", "mark every issue of the app that changed"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Read with the key from packrat login, each issue in packrat issues --json says whether it is unread:\n" +
				"it opened, changed status or got an analyst update since you last opened it. Marking it seen clears\n" +
				"that. Resolving, archiving or reopening it marks it too.",
			examples: []string{"packrat issues seen SHOP-41", "packrat issues seen --all"},
		},
		"issues priority": {
			summary: "set your own priority for an issue, as a mail's Not now does",
			usage:   "packrat issues priority ID low|high [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "issue ID, such as SHOP-41, from packrat issues"}, {"low|high", "low takes it out of the morning mail and the Inbox; high keeps it there"}},
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Sets the issue's priority for the whole org, as Not now in a Packrat mail does. It stands until the\n" +
				"issue reopens: no daily summary rates over it. Use it for an issue that needs no one now but is not\n" +
				"fixed; resolve one that is. It needs the key from packrat login.",
			examples: []string{"packrat issues priority SHOP-41 low"},
		},
		"issues reopen": {
			summary:  "reopen a resolved or archived issue",
			usage:    "packrat issues reopen ID [--app SERVICE] [--json]",
			args:     [][2]string{{"ID", "issue ID, such as SHOP-41"}},
			flags:    [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			examples: []string{"packrat issues reopen SHOP-41"},
		},
		"queue list": {
			summary: "list the failed pull requests and urgent issues that wait for an agent",
			usage:   "packrat queue list [--app SERVICE] [--json]",
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "A pull request waits in the queue while it did not work or worked in part, it went live in the\n" +
				"last 30 days, an issue it opened is still unresolved (or it has none), and no agent has ended it.\n" +
				"An issue waits while it is open in production, its priority is high or critical, its fix is one an\n" +
				"agent can make (not a decision, someone else's or nothing to fix), and no agent has ended it since\n" +
				"it last opened. An issue a failed pull request opened or names comes in with the pull request.\n\n" +
				"A coding agent claims one item at a time, finds out why it failed in production, and ends it. The\n" +
				"Packrat plugin for Claude Code does this with /packrat:loop, and the queue webhook starts one for\n" +
				"you (packrat queue webhook).\n\n" +
				"WHY is a pull request's verdict or an issue's priority. STATE is queued (nothing has touched it),\n" +
				"sent (Packrat sent the webhook, and no agent has claimed it yet) or claimed (an agent has it, with\n" +
				"the agent or where it runs). A queued item whose webhook failed says so, with the receiver's status\n" +
				"code. The list is in the order packrat queue claim hands them out: the failed pull requests first,\n" +
				"the oldest verdict first, then the issues, critical before high.\n\n" +
				"The last line says what works the queue: the webhook, or a loop on a computer and whether it is\n" +
				"waiting, working on an item or stopped. With none running and something waiting, it gives the\n" +
				"command that starts one: claude --worktree packloop \"/packrat:loop\".",
			examples: []string{"packrat queue list"},
		},
		"queue claim": {
			summary: "claim a failed pull request or an urgent issue to work on",
			usage:   "packrat queue claim [NUMBER|URL|ID] [--wait] [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL|ID", "the pull request, or the issue's ID such as SHOP-52, to claim (default: the first that waits)"}},
			flags: [][2]string{{"--wait", "with no pull request named, when nothing waits, ask again each minute until something does"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Claims an item and prints it. For a pull request: the deploy, each failed check with what was\n" +
				"expected and what happened instead, and the issues it left open. For an issue: what is wrong, its\n" +
				"priority, what its fix will likely take and the check that judges it. Packrat hands an item to one\n" +
				"agent, so report how it ends with packrat queue done. One claimed with no ending goes back to the\n" +
				"queue after two hours.\n\n" +
				"Name the item when you were started for it, such as by the queue webhook. If another agent has\n" +
				"claimed it, the command says so and fails: stop, there is nothing to do. In a Claude Code cloud\n" +
				"session (CLAUDE_CODE_REMOTE=true), the claim says so, and Packrat links the session the webhook\n" +
				"started.\n\n" +
				"With --json, the answer is {\"app\", \"item\", \"waiting\"}, and item is null when nothing waits.\n" +
				"Each item claimed is a line in the log (packrat queue log).",
			examples: []string{"packrat queue claim", "packrat queue claim 482", "packrat queue claim SHOP-52", "packrat queue claim --wait --json"},
		},
		"queue done": {
			summary: "report how a failed pull request or an issue ended",
			usage:   "packrat queue done NUMBER|URL|ID --ending ENDING --note TEXT [--fix PR|COMMIT] [--check ID] [--file FILE] [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL|ID", "pull request number or GitHub URL, or the issue's ID such as SHOP-52"}},
			flags: [][2]string{
				{"--ending=<value>", "for a pull request: fix, fixed-already, excuse, replace or needs-human; for an issue: fix, fixed-already, archive, replace or needs-human"},
				{"--note=<value>", "the cause and what you did, in two plain sentences"},
				{"--fix=<value>", "with fix, the pull request you opened; with fixed-already, the commit or pull request that fixed it"},
				{"--check=<value>", "with excuse or replace, the failed check (chk_…); not needed when only one failed"},
				{"--file=<value>", "with replace, the check that takes its place, as JSON (- reads stdin)"},
				{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Reporting the ending makes the change it names, and takes the item out of the queue. For a pull\n" +
				"request:\n\n" +
				"  fix            keeps the pull request that fixes it, and comments on the pull request\n" +
				"  fixed-already  keeps the commit or pull request that fixed it\n" +
				"  excuse         excuses the failed check, with the note as its reason, and works the verdict out again\n" +
				"  replace        excuses the failed check and asks for the check in --file in its place\n" +
				"  needs-human    changes nothing, and comments on the pull request with the note\n\n" +
				"For an issue:\n\n" +
				"  fix            keeps the pull request that fixes it. Write \"Fixes SHOP-52\" in its description, and\n" +
				"                 its deploy resolves the issue\n" +
				"  fixed-already  resolves the issue, as fixed by the commit or pull request named\n" +
				"  archive        archives the issue until it gets worse, with the note as its reason: nothing is wrong\n" +
				"  replace        replaces the issue's check with the fields in --file, keeping the rest\n" +
				"  needs-human    changes nothing; the issue waits for a person in the morning mail\n\n" +
				"For a pull request, the check in --file has the shape packrat check add takes. For an issue, it holds\n" +
				"the fields to change: title, claim, sql, fail_when, min_seen and lookback. Packrat runs its SQL\n" +
				"once, and refuses the ending when it fails. Each ending is an entry in the log (packrat queue log),\n" +
				"with what it changed and the note.",
			examples: []string{`packrat queue done 482 --ending fix --fix "#490" --note "The job ran a query for each table. It now reads the rows once."`,
				`packrat queue done 482 --ending excuse --check chk_7ha5k2m9x0qv --note "The 300 ms target was measured with a warm cache. Production serves the first request cold."`,
				`packrat queue done 482 --ending replace --file check.json --note "A timing limit did not test the failure. The new check counts failed syncs."`,
				`packrat queue done SHOP-52 --ending fix --fix "#651" --note "The cart query had no index. #651 adds one."`},
		},
		"queue log": {
			summary: "print what agents claimed here and how each ended",
			usage:   "packrat queue log [-n LINES]",
			flags:   [][2]string{{"-n=<value>", "how many lines to print, from the end (default: 40)"}},
			description: "The log is a text file on this computer, in this repository's .git directory\n" +
				"(.git/packrat/loop.log), so it is never committed and every worktree of the repository shares it.\n" +
				"packrat queue claim adds a line for each item it hands out, and packrat queue done adds\n" +
				"one for each ending, with what Packrat changed and the note. A cloud session's log goes with the\n" +
				"session, so for those, the pull request's page is the record.",
			examples: []string{"packrat queue log", "packrat queue log -n 100"},
		},
		"queue webhook": {
			summary: "see the app's queue webhook and its recent deliveries",
			usage:   "packrat queue webhook [--app SERVICE] [--json]",
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "The queue webhook is the request Packrat sends when an item enters the app's queue, so a\n" +
				"coding agent starts on it without you. Point it at a Claude Code cloud task's API trigger, or at\n" +
				"anything that takes JSON. It belongs to the production app, which is the one with a queue.\n\n" +
				"This prints its format, URL and the end of its secret, then the deliveries of the last 30 days.\n" +
				"The commands: set, test, deliveries, resend and remove.",
			examples: []string{"packrat queue webhook", "packrat queue webhook --json"},
		},
		"queue webhook set": {
			summary: "set the app's queue webhook, and send it a test",
			usage:   "packrat queue webhook set --format claude-code|json --url URL [--secret-stdin] [--app SERVICE] [--json]",
			flags: [][2]string{{"--format=<value>", "claude-code, for a Claude Code task's API trigger, or json"},
				{"--url=<value>", "the https:// address Packrat sends to: for a Claude Code task, its fire URL"},
				{"--secret-stdin", "read the secret from stdin rather than a prompt"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "The secret is read from stdin, never from a flag, so it stays out of your shell's history. At a\n" +
				"terminal you're asked for it, and what you type isn't shown. For claude-code it is the task's\n" +
				"token (sk-ant-oat01-…), sent as a bearer token. For json it is what Packrat signs each body with\n" +
				"(Packrat-Signature: sha256=…); give none and Packrat makes one, which it shows this once.\n\n" +
				"Saving sends a test. If the test fails, the webhook is still saved, and the command fails so you\n" +
				"see it. For a Claude Code task, the test starts a short session.",
			examples: []string{"packrat queue webhook set --format claude-code --url https://api.anthropic.com/v1/claude_code/routines/trig_01ABC/fire",
				"pbpaste | packrat queue webhook set --format claude-code --url https://api.anthropic.com/v1/claude_code/routines/trig_01ABC/fire --secret-stdin",
				"packrat queue webhook set --format json --url https://ci.example.com/hooks/packrat"},
		},
		"queue webhook test": {
			summary: "send the queue webhook a test",
			usage:   "packrat queue webhook test [--app SERVICE] [--json]",
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Sends \"test\" in place of a pull request, and says how the receiver answered. For a Claude Code\n" +
				"task, that starts a short session. The command fails when the delivery does.",
			examples: []string{"packrat queue webhook test"},
		},
		"queue webhook deliveries": {
			summary: "list the queue webhook's deliveries, or show one",
			usage:   "packrat queue webhook deliveries [ID] [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "a delivery (dlv_…) to show with its request, response and each try"}},
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Lists what the webhook sent in the last 30 days, newest first: the pull request or test, how the\n" +
				"receiver answered, and how many tries it took. Packrat tries a network failure, a 429 or a 5xx up to\n" +
				"three more times. Name a delivery to see the request Packrat sent, with the secret cut to its last\n" +
				"four characters, the response it got, and each try.",
			examples: []string{"packrat queue webhook deliveries", "packrat queue webhook deliveries dlv_8k2m4x9qa1"},
		},
		"queue webhook resend": {
			summary: "send a delivery's request again",
			usage:   "packrat queue webhook resend ID [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "the delivery (dlv_…) to send again"}},
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Sends the same request again, as a new delivery that points back at the first. For a Claude Code\n" +
				"task, that starts another session. The command fails when the new delivery does.",
			examples: []string{"packrat queue webhook resend dlv_8k2m4x9qa1"},
		},
		"queue webhook remove": {
			summary: "stop the app's queue webhook",
			usage:   "packrat queue webhook remove [--app SERVICE] [--json]",
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Packrat stops sending a request when a pull request enters the queue. Work already started carries\n" +
				"on. For a Claude Code task, delete its token on claude.ai too, so nothing else can start the task.",
			examples: []string{"packrat queue webhook remove"},
		},
		"goals list": {
			summary: "list an app's goals and how each measure is moving",
			usage:   "packrat goals list [--all] [--app SERVICE] [--json]\n  $ packrat goals [--all] [--app SERVICE] [--json]",
			flags:   [][2]string{{"--all", "include dropped goals"}, {"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "A goal is what a group of pull requests is for, such as \"Search finds what a member typed\". Each\n" +
				"has up to four measures: reach (who uses it), success (it does what it is for), return (they come\n" +
				"back) and guardrail (nothing else got worse; a goal may have several). A measure is SQL over the\n" +
				"week with a target, such as value >= 0.75.\n\n" +
				"Each goal is a line: ◆ when a pull request toward it went live in the last 14 days, its name and\n" +
				"key, how many pull requests count toward it, the last one's date, and met or dropped. Under it,\n" +
				"each measure: its kind, its latest week's value (a share as a percent), its target and its trend:\n" +
				"moving (toward the target), flat, away, met, or unread. An unread measure has no SQL yet, and\n" +
				"add: says what to record so Packrat can read it. Goals in focus come first.",
			examples: []string{"packrat goals", "packrat goals --all --json"},
		},
		"goals show": {
			summary: "show a goal, its measures and its pull requests",
			usage:   "packrat goals show KEY [--app SERVICE] [--json]",
			args:    [][2]string{{"KEY", "the goal's key, such as cb-search, from packrat goals"}},
			flags:   [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Shows who the goal is for and its decision rule, then each measure with its ID, its weekly values\n" +
				"(with how many it saw) and its SQL, then each pull request toward it, newest first: the measure it\n" +
				"moves, the outcome it named, and whether that outcome moved, did not move or can't be told.",
			examples: []string{"packrat goals show cb-search"},
		},
		"goals add": {
			summary: "add a goal to an app",
			usage:   "packrat goals add --file FILE [--app SERVICE] [--json]",
			flags:   [][2]string{{"--file=<value>", "the goal, as JSON (- reads stdin)"}, {"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "The goal is {\"goal\", \"name\", \"for\", \"decision_rule\", \"measures\": [{\"kind\", \"what\", \"sql\",\n" +
				"\"target\", \"add\"}]}. goal is the key: lowercase letters, digits and hyphens, unique in the app.\n" +
				"kind is reach, success, return or guardrail. sql returns one row with value and seen for the week\n" +
				"from getvariable('since') to getvariable('until'), and target is a condition over that row. A\n" +
				"measure Packrat can't read yet has no sql, and add says what to record. Packrat runs each\n" +
				"measure's SQL once and refuses the goal when one fails. It belongs to the production app.",
			examples: []string{"packrat goals add --file goal.json", "packrat goals add --file - < goal.json"},
		},
		"goals done": {
			summary:     "mark a goal met",
			usage:       "packrat goals done KEY --reason TEXT [--app SERVICE] [--json]",
			args:        [][2]string{{"KEY", "the goal's key, from packrat goals"}},
			flags:       [][2]string{{"--reason=<value>", "why it is met, in one plain sentence (required)"}, {"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "A met goal stays in packrat goals, after the active ones. Run packrat goals reopen to make it active again.",
			examples:    []string{`packrat goals done cb-search --reason "78% of searchers click a result, three weeks running."`},
		},
		"goals drop": {
			summary:     "stop pursuing a goal",
			usage:       "packrat goals drop KEY --reason TEXT [--app SERVICE] [--json]",
			args:        [][2]string{{"KEY", "the goal's key, from packrat goals"}},
			flags:       [][2]string{{"--reason=<value>", "why you stopped, in one plain sentence (required)"}, {"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "A dropped goal leaves packrat goals; packrat goals --all lists it. Run packrat goals reopen to make it active again.",
			examples:    []string{`packrat goals drop cb-search --reason "Under 30% came back by Jan 4."`},
		},
		"goals reopen": {
			summary:  "make a met or dropped goal active again",
			usage:    "packrat goals reopen KEY [--app SERVICE] [--json]",
			args:     [][2]string{{"KEY", "the goal's key, from packrat goals --all"}},
			flags:    [][2]string{{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			examples: []string{"packrat goals reopen cb-search"},
		},
		"goals measure add": {
			summary: "add a measure to a goal",
			usage:   "packrat goals measure add KEY --file FILE [--app SERVICE] [--json]",
			args:    [][2]string{{"KEY", "the goal's key, from packrat goals"}},
			flags:   [][2]string{{"--file=<value>", "the measure, as JSON (- reads stdin)"}, {"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "The measure is {\"kind\", \"what\", \"sql\", \"target\", \"add\"}, as in packrat goals add. A goal has one\n" +
				"reach, success and return measure, and any number of guardrails. Packrat runs the SQL once first.",
			examples: []string{"packrat goals measure add cb-search --file measure.json"},
		},
		"goals measure replace": {
			summary: "replace a goal's measure with another of its kind",
			usage:   "packrat goals measure replace ID --reason TEXT [--sql SQL] [--target EXPR] [--what TEXT] [--add TEXT] [--app SERVICE] [--json]",
			args:    [][2]string{{"ID", "the measure's ID (gms_…), from packrat goals show"}},
			flags: [][2]string{
				{"--reason=<value>", "why the measure is wrong, in one plain sentence (required)"},
				{"--sql=<value>", "the new SQL, returning one row with value and seen; - reads it from stdin"},
				{"--target=<value>", "the condition over the row that holds when the goal is met, such as value >= 0.75"},
				{"--what=<value>", "what the measure counts, in plain words"},
				{"--add=<value>", "what to record so Packrat can read it, for a measure with no SQL"},
				{"--app=<value>", "app to use (default: the app connected to this checkout's repository)"}, {"--json", "output the API response as JSON"}},
			description: "A measure never changes. This closes the measure, which keeps its weeks, and opens a new one of\n" +
				"the same kind. Each flag you leave out keeps the old measure's value. Packrat runs the new SQL once\n" +
				"before it keeps it.",
			examples: []string{
				`packrat goals measure replace gms_x1 --reason "Count a click within 30 minutes, not the session" --sql - < success.sql`,
				`packrat goals measure replace gms_x1 --reason "75% was too low" --target "value >= 0.8"`,
			},
		},
		"pr goal": {
			summary: "move a pull request to another goal, or to none",
			usage:   "packrat pr goal NUMBER|URL KEY|none [--measure KIND] [--outcome TEXT] [--reason TEXT] [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL", "pull request number or GitHub URL"}, {"KEY|none", "the goal's key, from packrat goals, or none for a pull request no goal is for"}},
			flags: [][2]string{
				{"--measure=<value>", "the measure it moves: reach, success, return or guardrail"},
				{"--outcome=<value>", "what it will change, with a number and a time, such as \"Retyped searches fall from 40% to under 30% within two weeks.\""},
				{"--reason=<value>", "why it moves"},
				{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"},
				{"--json", "output the API response as JSON"}},
			description: "A pull request names its goal in its checks draft. Use this for one that named the wrong goal or\n" +
				"none, before or after it ships.",
			examples: []string{`packrat pr goal 663 cb-search --measure success --outcome "Searchers who click a result rise from 59% to 70% within two weeks."`,
				`packrat pr goal 663 none --reason "A dependency bump."`},
		},
		"pr show": {
			summary: "show how a pull request performed in production",
			usage:   "packrat pr show NUMBER|URL [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL", "pull request number or GitHub URL"}},
			flags: [][2]string{
				{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Shows the goal it counts toward and the outcome it named, then each deploy that included the pull\n" +
				"request, with the analyst's verdict, the evidence and any checks. With a number, the repository is the origin remote of the current directory. Exits 3\n" +
				"when no app is connected to the repository: run packrat setup.",
			examples: []string{"packrat pr show 482", "packrat pr show https://github.com/acme/shop/pull/482"},
		},
		"pr archive": {
			summary: "stop verifying a pull request",
			usage:   "packrat pr archive NUMBER|URL [--reason TEXT] [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL", "pull request number or GitHub URL"}},
			flags: [][2]string{
				{"--reason=<value>", "why, for the analyst to read at each look"},
				{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Archives a pending verification, as Archive on PR Verifications does: the analyst stops looking\n" +
				"at the pull request and its open checks are cancelled. A verification that already has a verdict\n" +
				"can't be archived. Run packrat pr unarchive to move it back.",
			examples: []string{"packrat pr archive 482", `packrat pr archive 482 --reason "Reverted in #483."`},
		},
		"pr unarchive": {
			summary:     "verify an archived pull request again",
			usage:       "packrat pr unarchive NUMBER|URL [--app SERVICE] [--json]",
			args:        [][2]string{{"NUMBER|URL", "pull request number or GitHub URL"}},
			flags:       [][2]string{{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Moves the verification back to pending and opens again the checks the archive cancelled.",
			examples:    []string{"packrat pr unarchive 482"},
		},
		"pr seen": {
			summary: "mark a pull request's verification seen, as opening it in Claude Code does",
			usage:   "packrat pr seen NUMBER|URL|--all [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL", "pull request number or GitHub URL"}},
			flags: [][2]string{{"--all", "mark every pull request of the app"},
				{"--app=<value>", "app to use (default: the app connected to the pull request's repository)"}, {"--json", "output the API response as JSON"}},
			description: "Read with the key from packrat login, packrat pr show --json says whether a pull request is unread:\n" +
				"it deployed, a check got a result or its verdict landed since you last opened it. Each check says\n" +
				"whether its result is new. Marking it seen clears both.",
			examples: []string{"packrat pr seen 482", "packrat pr seen --all"},
		},
		"pr checks set": {
			summary: "declare the checks a pull request ships with",
			usage:   "packrat pr checks set [NUMBER|URL] --file FILE [--dry-run] [--app SERVICE] [--json]",
			args:    [][2]string{{"NUMBER|URL", "pull request number or GitHub URL (not needed with --dry-run)"}},
			flags: [][2]string{
				{"--file=<value>", "the draft, as JSON (- reads stdin)"},
				{"--dry-run", "check the draft and keep nothing"},
				{"--app=<value>", "app to use (default: the app connected to the repository)"},
				{"--json", "output the API response as JSON"},
			},
			description: "Sends the checks a pull request ships with, replacing any it declared before. Each check is SQL\n" +
				"that returns one row with a seen column, and conditions over that row: [{\"title\", \"claim\", \"sql\",\n" +
				"\"pass_when\", \"fail_when\", \"min_seen\", \"window\", \"at_end\"}], or {\"none\": \"why production cannot\n" +
				"show this change\"}. Packrat runs each check's SQL once to check it, and refuses a draft whose SQL fails.\n" +
				"After the deploy that ships the pull request, each runs every five minutes until its window ends. See\n" +
				"https://packrat.sh/docs/api#put-pullsnumberchecks for the fields. Once a deploy has shipped the pull\n" +
				"request, add a check with packrat check add. Exits 3 when Packrat does not verify the repository.",
			examples: []string{"packrat pr checks set --dry-run --file checks.json", "packrat pr checks set 482 --file checks.json"},
		},
		"pr checks draft": {
			summary: "keep the checks draft of the branch you're on",
			usage:   "packrat pr checks draft --file FILE",
			flags:   [][2]string{{"--file=<value>", "the draft, as JSON (- reads stdin)"}},
			description: "Writes the draft where the Packrat plugin's hook reads it when you run gh pr create: in the\n" +
				"repository's .git directory, at packrat/checks/<branch>.json. The file is never committed. Use\n" +
				"it in a git worktree, where a session's file tools cannot write to the shared .git directory.\n" +
				"Validate the draft with packrat pr checks set --dry-run --file and the path it prints.",
			examples: []string{"packrat pr checks draft --file checks.json", "packrat pr checks draft --file - < checks.json"},
		},
		"pr checks setup": {
			summary: "draft the checks of the pull request that adds Packrat to an app",
			usage:   "packrat pr checks setup",
			description: "Writes the draft for the branch you're on: after the deploy, Packrat receives request traces,\n" +
				"log lines and page views from the app. Run it before gh pr create for the pull request that\n" +
				"adds Packrat. The Packrat plugin for Claude Code declares the draft once the pull request has a\n" +
				"number. For any other pull request, draft checks from its diff and use packrat pr checks set.",
			examples: []string{"packrat pr checks setup"},
		},
		"sql": {
			summary: "query your telemetry with SQL",
			usage:   "packrat sql [SQL] [--app SERVICE] [-f FILE] [--quiet]",
			args:    [][2]string{{"SQL", "query to run (default: read from -f or stdin)"}},
			flags: [][2]string{
				{"--app=<value>", "app to query, if your org has more than one"},
				{"-f=<value>", "read the query from a file"},
				{"--quiet", "don't print the summary line to stderr"},
			},
			description: "Prints rows as NDJSON to stdout, and a summary line with the app that answered to stderr.",
			examples:    []string{`packrat sql "select count(*) from packrat_spans(since := current_date)"`, "packrat sql --app shop -f question.sql"},
		},
		"status": {
			summary: "verify that Packrat is receiving data",
			usage:   "packrat status [--app SERVICE/ENV] [--wait] [--json]",
			flags: [][2]string{
				{"--app=<value>", "app to check, as packrat apps lists it. Without it, shows every app"},
				{"--wait", "wait up to 5 minutes for new data to arrive, or end at once on data from the last 2 minutes. Without --app, waits for any app"},
				{"--json", "output the API response as JSON; a list of them for several apps"},
			},
			description: "Shows each signal, the sources that send it, and whether Packrat keeps it.",
			examples:    []string{"packrat status --wait", "packrat status --app shop/production"},
		},
		"check add": {
			summary: "add a check to a deployed pull request",
			usage:   "packrat check add --pull NUMBER [--app SERVICE] < check.json",
			flags: [][2]string{
				{"--pull=<value>", "pull request the check is for (sets the app from the origin remote)"},
				{"--app=<value>", "app to check, if your org has more than one"},
			},
			description: "Reads one check from stdin as JSON, in the shape packrat pr checks set takes. Packrat runs its SQL\n" +
				"once to check it, then every five minutes until its window ends.",
			examples: []string{"packrat check add --pull 482 < check.json"},
		},
		"check close": {
			summary: "cancel a pull request's check before it runs",
			usage:   "packrat check close ID",
			args:    [][2]string{{"ID", "check ID (chk_…)"}},
			description: "An issue's check moves its issue, so it is not closed: replace it (packrat check replace), or\n" +
				"archive the issue (packrat issues archive).",
			examples: []string{"packrat check close chk_7ha5k2m9x0qv"},
		},
		"check excuse": {
			summary:  "excuse a pull request's failed check that expected the wrong thing",
			usage:    "packrat check excuse ID --reason TEXT [--json]",
			args:     [][2]string{{"ID", "check ID, from packrat pr show"}},
			flags:    [][2]string{{"--reason=<value>", "what the check's target assumed, with the numbers, in one plain sentence (required)"}, {"--json", "output the API response as JSON"}},
			examples: []string{`packrat check excuse chk_9j27vcbgfdc8 --reason "A visitor turned away by the password prompt is not meant to count as a visit"`},
			description: "Use it when the change did what it was for and the check expected the wrong thing, such as when a\n" +
				"loop ended the pull request needing a human and you chose to keep the new behaviour. The check counts\n" +
				"as passed from now on, and Packrat works out the pull request's verdict again and comments on it. The\n" +
				"pull request's page shows the reason, and keeps who excused it. Needs your own key (packrat login).\n" +
				"An issue is not excused: archive it with packrat issues archive.",
		},
		"check replace": {
			summary: "replace a check that measured the wrong thing with another",
			usage:   "packrat check replace ID --reason TEXT [--sql SQL] [--fail-when EXPR] [--pass-when EXPR] [--min-seen N] [--lookback 1h|1d] [--window DURATION] [--at-end RESULT] [--title TEXT] [--claim TEXT] [--json]",
			args:    [][2]string{{"ID", "check ID, from packrat issues show or packrat pr show"}},
			flags: [][2]string{
				{"--reason=<value>", "why the check is wrong, in one plain sentence (required)"},
				{"--sql=<value>", "the new SQL, returning one row with a seen column; - reads it from stdin"},
				{"--fail-when=<value>", "the condition over the row's columns that holds while the problem is happening"},
				{"--min-seen=<value>", "how large seen must be for a run to count as passing"},
				{"--pass-when=<value>", "a pull request's check: the condition over the row's columns that passes it"},
				{"--lookback=<value>", "an issue's check: 1h or 1d, how often it runs, each run reading the time since the one before"},
				{"--window=<value>", "a pull request's check: how long it runs from now, such as 1h, 2d or 30m"},
				{"--at-end=<value>", "a pull request's check: passed or inconclusive, its result if its window ends with no decision"},
				{"--title=<value>", "what is true when the problem is gone"},
				{"--claim=<value>", "what must be true in production, in one sentence"},
				{"--json", "output the API response as JSON"},
			},
			description: "A check never changes: this opens a new one in its place, and the old one keeps its runs. Each\n" +
				"flag you leave out keeps the old check's value. Packrat runs the new SQL once before it keeps it.\n" +
				"Needs your own key (packrat login), and keeps who replaced the check and why.\n\n" +
				"An issue's check is closed, and the new one moves the issue from now on. The issue's timeline shows\n" +
				"the reason, and Packrat's next summary reads it.\n\n" +
				"A pull request's check is closed if it is still open, or excused with the reason if it failed. The new\n" +
				"one makes the pull request pending again. To keep a failed check's result and only say it expected the\n" +
				"wrong thing, use packrat check excuse.",
			examples: []string{
				`packrat check replace chk_pvdkdt53hswz --reason "A summary that answers on its last turn finishes" --sql - < check.sql`,
				`packrat check replace chk_pvdkdt53hswz --reason "Retries are expected" --fail-when "failures > 3"`,
			},
		},
		"check show": {
			summary:     "show a check's details",
			usage:       "packrat check show ID [--json]",
			args:        [][2]string{{"ID", "check ID, from packrat check list or packrat pr show"}},
			flags:       [][2]string{{"--json", "output the API response as JSON"}},
			description: "Shows what the check asks for, and the result once it has run.",
			examples:    []string{"packrat check show chk_7ha5k2m9x0qv"},
		},
		"check list": {
			summary: "list checks",
			usage:   "packrat check list [--app SERVICE] [--pull NUMBER] [--json]",
			flags: [][2]string{
				{"--app=<value>", "app to list checks for, if your org has more than one"},
				{"--pull=<value>", "only list checks for this pull request"},
				{"--json", "output the API response as JSON"},
			},
			description: "Shows one line per check: the pull request, how far it has got or when it closed (in UTC), and the\n" +
				"start of what it asks. Open checks are listed first. Run packrat check show for the full text.",
			examples: []string{"packrat check list", "packrat check list --pull 482"},
		},
	}
}

// helpAsked says whether args ask for help, and for what: `packrat help pr show`, `packrat pr show --help`.
func helpAsked(args []string) ([]string, bool) {
	if len(args) > 0 && args[0] == "help" {
		return args[1:], true
	}
	var words []string
	asked := false
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help" || arg == "-help":
			asked = true
		case !asked && !strings.HasPrefix(arg, "-") && len(words) < 3:
			words = append(words, arg)
		}
	}
	return words, asked
}

// helpFor is the help of what words name: nothing for the CLI, a topic, or a command. The words are
// the arguments before the first flag; the ones after a command's name are its own arguments.
func helpFor(words []string) (string, bool) {
	if len(words) == 0 {
		return topLevelHelp(), true
	}
	if len(words) > 2 {
		if c, found := commands()[strings.Join(words[:3], " ")]; found {
			return commandHelp(c), true
		}
	}
	if len(words) > 1 {
		if c, found := commands()[words[0]+" "+words[1]]; found {
			return commandHelp(c), true
		}
	}
	if c, found := commands()[words[0]]; found {
		return commandHelp(c), true
	}
	if t, found := topics()[words[0]]; found {
		return topicHelp(words[0], t), true
	}
	return "", false
}

func topLevelHelp() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nVERSION\n  packrat/%s %s-%s\n\nUSAGE\n  $ packrat [COMMAND]\n\n", tagline, version, runtime.GOOS, runtime.GOARCH)
	var topicRows, commandRows [][2]string
	for name, t := range topics() {
		topicRows = append(topicRows, [2]string{name, t.summary})
	}
	for name, c := range commands() {
		if !strings.Contains(name, " ") {
			commandRows = append(commandRows, [2]string{name, c.summary})
		}
	}
	width := max(columnWidth(topicRows), columnWidth(commandRows))
	b.WriteString("TOPICS\n" + tableAt(topicRows, width) + "\nCOMMANDS\n" + tableAt(commandRows, width))
	b.WriteString("\nORGS\n" +
		"  A command reads one of your orgs: the one --org or PACKRAT_ORG names, else the one whose app\n" +
		"  --app names or whose app reads this checkout's GitHub repository, else your only org.\n")
	return b.String()
}

func topicHelp(name string, t topic) string {
	var rows [][2]string
	for full, c := range commands() {
		if strings.HasPrefix(full, name+" ") {
			rows = append(rows, [2]string{full, c.summary})
		}
	}
	return fmt.Sprintf("%s\n\nUSAGE\n  $ packrat %s COMMAND\n\nCOMMANDS\n%s", t.summary, name, table(rows))
}

func commandHelp(c command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nUSAGE\n  $ %s\n", c.summary, c.usage)
	if len(c.args) > 0 {
		b.WriteString("\nARGUMENTS\n" + table(c.args))
	}
	if len(c.flags) > 0 {
		b.WriteString("\nFLAGS\n" + table(c.flags))
	}
	if c.description != "" {
		b.WriteString("\nDESCRIPTION\n")
		for _, line := range strings.Split(c.description, "\n") {
			b.WriteString(strings.TrimRight("  "+line, " ") + "\n")
		}
	}
	if len(c.examples) > 0 {
		b.WriteString("\nEXAMPLES\n")
		for _, example := range c.examples {
			b.WriteString("  $ " + example + "\n")
		}
	}
	return b.String()
}

// table writes rows as two aligned columns, sorted by the first.
func table(rows [][2]string) string { return tableAt(rows, columnWidth(rows)) }

func columnWidth(rows [][2]string) int {
	width := 0
	for _, row := range rows {
		width = max(width, len(row[0]))
	}
	return width
}

func tableAt(rows [][2]string, width int) string {
	sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, row[0], row[1])
	}
	return b.String()
}
