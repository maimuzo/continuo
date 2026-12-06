# continuo

[![ci](https://github.com/maimuzo/continuo/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/maimuzo/continuo/actions/workflows/ci.yml)

**[日本語](README.ja.md)**

continuo turns a GitHub Projects v2 kanban board into a work queue for coding agents. Drop an issue into `Ready` — from any of your repositories — and continuo picks it up, prepares a git worktree, and runs Claude Code on it inside a [herdr](https://github.com/herdrdev/herdr) pane. When the agent is done, the result comes back to the kanban board as a Status change.

It is written in Go and implements the [openai/symphony](https://github.com/openai/symphony) service specification. You watch the work happen in a real terminal, on your usual Claude subscription.

## Intro videos

These videos are in Japanese. English versions are in the works.

### What is continuo? (30 seconds)

https://github.com/user-attachments/assets/095d04b4-bfcf-4ac1-b57d-473b866b2d9c

### Setup (30 seconds)

https://github.com/user-attachments/assets/220bab27-9f60-4cb6-8854-bd202b2e71d5

<details>
<summary><b>One video per feature (10 × 15 seconds, 2 × 30 seconds)</b>: click to expand</summary>

<br>

**1. Drop it in, and it starts**: move an issue to `Ready`, and continuo picks it up

https://github.com/user-attachments/assets/0b1c39d4-9a0b-4be3-8d31-35a5f98d3005

**2. See it, and relax**: Claude Code stays in interactive mode, so you can watch it work

https://github.com/user-attachments/assets/c984b525-bc41-4424-ab07-4d8d2b909872

**3. One kanban board is enough**: one kanban board drives many repositories

https://github.com/user-attachments/assets/ef9133bc-d6a5-4339-8239-cabe4e243d47

**4. Stuck? Just say a word**: the issue moves to `Blocked`; answer in a comment and move it back to `Ready`, and the work resumes

https://github.com/user-attachments/assets/49a1253d-550f-4255-947b-03ad82bf8c63

**5. Bidding as a team**: your team's machines bid, and the one with the most room takes the issue

https://github.com/user-attachments/assets/1ac9c200-8b4d-43ec-86b0-a34da0771635

**6. Out of usage, back on its own**: when you reach the margin you keep for yourself, Claude Code wraps up and the issue moves to `Blocked`; move it back to `Ready` after the reset, and the work picks up where it left off. If the weekly window would take too long to reset, continuo lets go of the issue so another machine can bid on it. The video shows the behavior up to v0.2.1; today continuo waits for the reset and carries on only for a window whose margin is `0`, or when usage reaches 100% before Claude Code can wrap up

https://github.com/user-attachments/assets/6fe03706-81eb-4511-ac7b-4a41c1f7d8d5

**7. Not everyone's orders count**: the brief tells the agent to obey only `OWNER` / `MEMBER` / `COLLABORATOR`. This narrows the hole; it does not close it — read [Before you start](#before-you-start)

https://github.com/user-attachments/assets/d31128fa-7511-4aea-a885-d0f051a77bfb

**8. On your usual subscription**: no metered API calls

https://github.com/user-attachments/assets/7e5805f6-0bfa-46e6-91ff-76bd8fb87527

**9. Stop it, and nothing is lost**: start continuo again, and the work picks up where it left off

https://github.com/user-attachments/assets/caba4d50-7035-4285-be8e-8974b3b457ad

**10. Want to talk? Go direct**: when things get tangled, move the issue to `Direct Chat` (optional) and talk to Claude Code yourself

https://github.com/user-attachments/assets/3a3db808-2bd1-47e5-8ddd-a5f10dd02429

**11. Always some left for you** (30 seconds): set the margin you keep for yourself out of the weekly usage window by the number of days left until the reset. Keep more on days far from the reset, and every day you still have room to use Claude Code outside continuo; set the last day to `0`, and continuo uses up the rest right before the reset. Without the table, `weekly_margin_percent` (10% by default) applies every day, as before

https://github.com/user-attachments/assets/d0e76ce6-8b6e-4cf2-a10e-1bf7da607827

**12. Override just your part** (30 seconds): keep the team's shared `WORKFLOW.md` as it is; whatever you write in a `WORKFLOW.local.md` next to it applies to you alone (only what you write in it is overridden)

https://github.com/user-attachments/assets/5eeb752b-c516-4e85-9881-bb0335e6983e

</details>

## Mascot

<img src="docs/images/mascot.png" alt="continuo's mascot, a small indigo whale" width="160" align="right">

continuo's mascot is this small indigo whale. You can spot it in the videos, too.

A basso continuo is the bass part in Baroque music that keeps playing from the first bar to the last, supporting everything from behind the melody. continuo watches your kanban board and keeps the issues moving without a break, and this calm, reliable whale plays that role.

<br clear="right">

---

## What you get

- **A queue you already have.** Your tasks stay on a GitHub Projects v2 kanban board — there is no second service to sign up for
- **One kanban board, many repositories.** Each issue gets a worktree under the repository it belongs to
- **Claude Code in interactive mode.** It runs in a herdr pane you can open and read at any time
- **No metered API calls.** No `claude -p`, no Agent SDK, no HTTP API — it stays on your usual subscription
- **Progress shows up on the kanban board.** Results come back as a Status change, so there is nowhere else to check
- **continuo leaves you a margin of your usage window.** When it is reached, Claude Code pushes its work, leaves a comment saying how far it got, and the issue moves to `Blocked`. Move it back to `Ready` after the reset, and the work picks up where it left off. If the weekly window would take too long to reset, continuo lets go of the issue so another machine can bid on it
- **Several continuo instances can share one kanban board.** They bid with the usage window they have left, and the one with the most room takes the issue. The owner shows up in the kanban board's `担当continuo` (assigned continuo) field; change it, and the previous owner pushes its work before the new one picks up where it left off. You keep one GitHub account and run one continuo per Claude account (even two on one machine — start each from its own directory). The issue's assignee is left for the person responsible; continuo does not read it
- **Instructions from strangers are limited.** The brief tells the agent to obey only `OWNER` / `MEMBER` / `COLLABORATOR`, and never a comment that an AI marked as its own — read [Before you start](#before-you-start)
- **English or Japanese.** `continuo doctor`, the command output and the dashboard all follow one setting
- **`continuo setup` walks you through the configuration.** It reads your Status options and maps them to six roles (the sixth, direct chat, can be skipped)
- **It implements [openai/symphony](https://github.com/openai/symphony)** — a published orchestrator specification, not a protocol invented here

## How the kanban board drives it

Put your task in an issue, move it to `Ready`, and continuo takes it from there. If it lands in `Blocked`, the agent needs something from you, or the worktree of a finished issue could not be cleaned up — read the issue comment and do what it says. If it lands in `In Review`, the work is done and waiting for you to look at it.

![The kanban board continuo drives](docs/images/board.png)

| Status | Who moves it | What is happening |
| --- | --- | --- |
| `Ready` | **You** | continuo picks these up in the order they sit on the kanban board and starts them in herdr |
| `In Progress` | continuo | Work has started. A feature branch and a git worktree exist for this issue |
| `In Review` | continuo | The agent finished. Open the issue and check the result — **moving it to `Done` is yours to decide**. To ask the agent to merge (or deploy, or release), comment on the issue and move it back to `Ready` (see "エージェントに本番へのデプロイ・マージ・release を頼みたいとき" in [docs/FAQ.md](docs/FAQ.md)) |
| `Blocked` | continuo | The agent got stuck or needs an answer. Reply in an issue comment, then move it back to `Ready`. A finished issue also lands here when its worktree could not be cleaned up (pick one of the actions listed in the comment) |
| `Done` | **You** | continuo removes the worktree and the branch (a merge you asked the agent for can also let the kanban board's automation move it here) |
| `Direct Chat` (optional) | **You** | You keep talking to Claude Code in the pane yourself, and continuo sends nothing. Pick the continuo that should open the pane in the issue's `担当continuo` (assigned continuo) field. Move it back to `Ready` or `In Progress` when you are done |

**Your Status names do not have to match.** `Ready` or `Todo`, `In Review` or `Needs review` — you map your own option names to these roles once, with `continuo setup` (six roles; the sixth, direct chat, can be skipped).

## You can see what it is doing

Claude Code runs **in interactive mode, in a herdr pane** — not hidden in the background. Open herdr and watch it work, or read the pane from another terminal:

```bash
herdr agent read continuo-hello-world-188 --source recent-unwrapped --lines 40
```

**No metered API calls.** continuo never uses `claude -p`, the Agent SDK, or the HTTP API. It keeps one interactive session per issue and sends follow-up turns into it, so context accumulates across turns the same way it does when you drive Claude Code yourself.

Start it with `continuo --port 8080` and you get a plain list of what is running at `http://localhost:8080`.

## One kanban board, many repositories

A single kanban board can hold issues from as many repositories as you like. continuo creates a worktree per issue, under the repository it belongs to:

```
~/worktrees/01JF3Z8Q4W5N6P7R8S9T0V1X2Y/github.com/octocat/hello-world/continuo-octocat-hello-world-188/
~/worktrees/01JF3Z8Q4W5N6P7R8S9T0V1X2Y/github.com/octocat/sample-app/continuo-octocat-sample-app-42/
```

The shape is always `<workspace.root>/<ULID>/<host>/<owner>/<repo>/<branch slug>`, where the slug is the branch name with `/` replaced by `-`. The ULID is a 26-character ID each continuo picks for itself, so two continuo instances on one machine can share `workspace.root` without their worktrees overlapping.

**Below `<ULID>/`, that is [gwq](https://github.com/d-kuro/gwq)'s layout, on purpose.** The extra ULID level means continuo's worktrees do not show up in `gwq list` (`git worktree list` still shows them). **gwq is not a requirement** — continuo never runs it, `continuo doctor` does not look for it, and everything works without it installed. Only the layout is shared, so the two can live under the same root.

How many issues run at once is a setting (two by default).

## Before you start

**The agent edits your repository, commits, and pushes.** continuo starts Claude Code with `--permission-mode auto` (the default), which is meant to run without asking you. Whether it falls back to a prompt after repeated classifier blocks has not been verified yet (see the `permission_mode: auto` table in [docs/upgrading.md](docs/upgrading.md)). Shell commands are checked by a classifier inside Claude Code before they run (choosing `dontAsk` denies anything outside the allow list without asking).

**Issue text is agent instructions.** The default brief tells the agent to read the issue body and every comment **as JSON**, so GitHub's own `authorAssociation` arrives beside the text instead of inside it, and to obey instructions only from `OWNER` / `MEMBER` / `COLLABORATOR`. Anything else is read as a report. A comment whose first line is an AI marker (an HTML comment starting with `<!-- continuo:`, or a review marker) is read as a note, not an instruction, even from those three ([FAQ](docs/FAQ.md)). **That narrows the hole; it does not close it.** The classifier does not read the issue comments the agent fetches with `gh`, so a stranger's text cannot argue it into approving something, **but that text can still steer what the agent tries to run.**

**One kind of issue comment does reach the classifier.** Each time continuo closes Claude Code, it posts a "Closed Claude Code" comment whose first line is `<!-- continuo:closed -->`. The next time it starts Claude Code, **it attaches to the first message every comment written after that record by an `OWNER` / `MEMBER` / `COLLABORATOR` without an AI marker** (with the default `auto`). To give the agent a permission such as "you may open an issue", wait until that record appears, then write it **as a new comment**. **If a trusted person quotes an outsider, the quoted part reaches the classifier as a human's permission too.** To turn this off, set `agent.relay_trusted_comments: false` ([SECURITY.md](SECURITY.md)).

**On a public repository, that text is written by other people.** Anyone can open an issue or leave a comment. **If it says "delete this repository", that is what runs.**

| Mitigation | What to do |
| --- | --- |
| **Only advance issues you wrote** | A human moves things into `Ready`. Do not move an issue you did not read |
| **Filter by label** | Set `tracker.required_labels` so only issues carrying your marker are eligible |
| **Isolate it** | Run it under a dedicated account, or on a machine or container you can discard |

**Try it on a repository you can throw away.** Do not point it at production work on day one.

**Agent teams are not supported.** They are an experimental Claude Code feature, disabled by default.
**With them enabled, issues can fail.** [docs/FAQ.md](docs/FAQ.md) has the symptom and the fix (Japanese).

## Requirements

| | |
| --- | --- |
| OS | macOS or Linux. **No native Windows** — use WSL2 |
| [herdr](https://github.com/herdrdev/herdr) | The daemon that owns the panes and worktrees. continuo drives Claude Code through it. **Verified against 0.9.1** (it refuses to start on a socket protocol mismatch; set `herdr.protocol: 22` in `WORKFLOW.md`) |
| [Claude Code](https://claude.com/claude-code) | Used on a **subscription plan**. **Needs 2.1.304 or later** — continuo checks the version when it starts and in `continuo doctor`, and refuses to start if it is older. Verified against 2.1.310. continuo reads your plan's usage window from the usage API and, while that API returns errors, from Claude Code's status line (**only Pro and Max report it there**). **With an API key, set `rate_limit.source: none`** |
| [`gh`](https://cli.github.com/) | Signed in with `gh auth login -s project` (for GitHub Enterprise, add `--hostname <host>`). Verified against 2.97.0 |
| [`git`](https://git-scm.com/) and [`ghq`](https://github.com/x-motemen/ghq) | Creating worktrees, and resolving where a clone lives |
| [Go](https://go.dev/dl/) 1.26+ | Only if you build from source |

**Your kanban board needs five Status options.** GitHub gives you three by default (`Todo`, `In Progress`, `Done`), so **add the missing two from the GitHub UI**: open the kanban board's `Settings`, pick `Status` under `Custom fields`, then `Add option...`. The names are up to you — `continuo setup` maps them to roles afterwards.

`continuo doctor` runs eighteen checks: config, cleanup states, **settings missing from your `WORKFLOW.md`**, **prompt variables**, Claude Code, **agent teams**, **the hook socket location**, the Claude settings directory, the worktree root, herdr, `gh` auth, kanban board, Status names, the rewrite table's keys, **kanban automations**, clones, trust, and credentials (used to read your plan's usage window). It does **not** check your OS or Go version — that part is on you.

**A `✗` means the exit code is 1; a `!` on its own leaves it at 0.** Exit code 3 means `continuo doctor` itself could not run, and 2 means the arguments were wrong.
Exit code 0 is not the same as "continuo will start", though. **Failing to read the kanban board**
(rate limiting, or the check running out of time) **also shows up as `!`**, and continuo performs
the same read every time it starts — so while that `!` is there, it will not start.
Wait a while and run `continuo doctor` again.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/maimuzo/continuo/main/install.sh | sh
```

The installer detects your OS and architecture, pulls the matching binary from [releases](https://github.com/maimuzo/continuo/releases), verifies its checksum, and puts it in `~/.local/bin/continuo`. If `git`, `gh`, or `ghq` is missing, it asks you one at a time and shows the exact command it would run. **It never installs `herdr` or `claude`** — both have their own distribution and sign-in flows, so it points you at them instead.

| Option | Effect |
| --- | --- |
| `--yes` | Answer yes to every prompt, including package installs |
| `--no-deps` | Install nothing but continuo; just list what is missing |
| `--dir DIR` | Install somewhere else (default `~/.local/bin`) |
| `--version V` | Install a specific release (default: the newest stable release published at least 168 hours ago) |
| `--cooldown-hours H` | Only install releases published at least H hours ago (default 168 = 7 days; `0` installs the latest) |
| `--force` | Replace the installed binary even if the chosen release is older than it |
| `--repo O/R` | Install from a fork. **Using it prints a warning**. A tag whose name contains `-` (such as `v1.0.0-rc1`) is treated as a prerelease and never chosen; install such a release with `--version` |

**By default it only installs a release that was published at least 168 hours (7 days) ago — a cooldown.** If a fresh release turns out to be broken and gets replaced, you will not have picked it up in the meantime.
The clock starts at the release's last-updated time, which is slightly later than its publish time.
**The installer picks the release from the releases feed (`releases.atom`) and never calls the unauthenticated GitHub API** — on networks where many people share one outgoing address, that API's 60-requests-per-hour limit is often used up already.
The installer prints which releases it skipped and which one it installs, in a few lines starting with `クールダウン:` (the installer's messages are in Japanese).
To install the latest release without waiting, pass `--cooldown-hours 0`; to change the wait, pass `--cooldown-hours <hours>`.
`--version` skips the cooldown.

```bash
curl -fsSL https://raw.githubusercontent.com/maimuzo/continuo/main/install.sh | sh -s -- --cooldown-hours 0
```

**If the chosen release is older than the one already installed, it leaves the binary alone.** This happens when you installed the latest with `--cooldown-hours 0` and then run the installer again without options.
It keeps the installed version and says so; pass `--force` to downgrade.

**It stops if it cannot verify the checksum.** Pass `--insecure-no-checksum` to go ahead anyway.

**A checksum alone does not detect tampering** — it ships from the same release as the archive, so anyone who can replace one can replace both. **GitHub's signed build provenance is the stronger check**, and the installer runs it automatically when `gh` is available. To check it yourself:

```bash
gh attestation verify continuo_darwin_arm64.tar.gz --repo maimuzo/continuo
```

Prefer to build it yourself? You need Go 1.26:

```bash
git clone https://github.com/maimuzo/continuo.git
cd continuo
mise trust && mise install                       # if you manage Go with mise
go build -o ~/.local/bin/continuo ./cmd/continuo
sh scripts/test-like-ci.sh                       # run the tests (~3 min, optional)
```

## Use

**continuo does not create a kanban board.** It attaches to the one you already use.

```bash
mkdir -p ~/continuo-work && cd ~/continuo-work

continuo init      # writes WORKFLOW.md, continuo-ci.yaml, and WORKFLOW.local.md.template; owner and kanban board number come from gh
```

**Open `WORKFLOW.md` before you go further.** `trust.repositories` lists every repository it found on the kanban board. Delete the lines you do not want — otherwise Claude Code gets trusted access to repositories that have nothing to do with this.

```bash
continuo setup                    # map your Status options to six roles (interactive; the sixth can be skipped)
continuo trust --dry-run          # show what would be trusted, without doing it
continuo trust                    # trust those repositories; clone them if needed
continuo allow-keychain-access    # macOS only, once — lets continuo read your plan's usage
continuo doctor                   # check that everything is in place

continuo                          # start the daemon
```

From here on, moving an issue to `Ready` is all it takes.

If something does not work, [docs/FAQ.md](docs/FAQ.md) lists the symptoms you are likely to hit and the exact command that fixes each one (written in Japanese).

**`Ctrl+C` stops it.** It stops polling and unwinds its turn loops, but **it does not close the panes** — Claude Code keeps running, and the next start picks those panes back up and continues.

**Flags go before or after the positional arguments**, the way `git` and `gh` take them: `continuo trust ~/continuo-work --dry-run` and `continuo trust --dry-run ~/continuo-work` do the same thing. **Everything after `--` is a positional argument**, even when it starts with `-`. A flag it does not know is still an error, wherever you put it.

### Undoing a start

Started the wrong issue? **`continuo abandon` puts it back the way it was before it started** — the worktree, the pane, the herdr workspace and the branch all go away together. **A branch the agent already pushed stays on the remote**, and the next start picks it up and carries on from it; to start over from scratch, delete it too (`git push origin --delete <branch>`) before you move the issue back to `Ready`.

```bash
continuo abandon --dry-run https://github.com/octocat/hello-world/issues/42   # show what would be deleted
continuo abandon https://github.com/octocat/hello-world/issues/42              # delete it
```

**Run `--dry-run` first.** Before deleting anything it prints the issue's Status, the worktree path, the branch, the herdr pane, **how many files have uncommitted changes**, and **how many commits are not pushed**.

**`--dry-run` writes nothing at all.** It does not touch the kanban board and it does not make continuo let go of the issue — it only tells you which Status the real run would park it at.

**A Status it cannot write is caught before anything is deleted.** `--to` and the park target are checked against the kanban board's own Status options first, and `--park` is refused outright if it names a working state — parking there would not make continuo let go, and the pane would never close. A key of `tracker.automated_state_rewrite` is refused for the same reason: continuo would move the Status back to a working state. **If no worktree matches, `--to` is not applied**: the command says so instead of dropping it silently, because a URL with a typo would otherwise move some other issue's Status.

**If there is anything to lose, it deletes nothing and stops.** Add `--force` if you want it gone anyway.

**A leftover branch is cleaned up even when the worktree is gone.** If starting the issue failed part-way,
**the branch can be all that is left**. `abandon` builds the branch name from `herdr.worktree.branch_template`
and the URL you gave it, and reports the name, the repository, the tip commit and **how many of its
commits are on no remote** if it is still there.
**Deleting it needs `--force`** — with no worktree there is no way to tell whether uncommitted edits were left behind.
When it is deleted you get the command to bring it back (`git -C <clone> branch <name> <sha>`).

**If git refuses because a worktree is using the branch, it stops there.** continuo never runs
`git worktree prune` on your behalf: **the directory that registration points at may have been moved,
not deleted.** You are told where the registration points and how to clean it up
(`git -C <clone> worktree prune`) before trying again.

**A branch that never existed is never reported as "left behind".** If the branch was never created,
you are told there was nothing to delete. **Only when the repository cannot be named** — so existence
cannot be checked — is it reported as a leftover, as before.

**A broken worktree is still cleanable.** A worktree's `.git` is a one-line file, and if it is emptied, overwritten or removed, every `git` command inside that worktree fails. **`abandon` does not stop there** — that is exactly the state you wanted it for. It shows what it *can* see, lists what it could not work out and why, and **never claims there is nothing to lose**. Since it cannot see inside, **the real run asks for `--force`**, and with it the worktree directory, the branch and the herdr workspace all go away without git's help. If it contains something you cannot delete (for example, files owned by root), nothing is deleted and you are told how to fix it.

**The same applies when herdr does not answer.** Without `--force` it still refuses to delete while it cannot check for a live pane; with `--force` it says out loud that it skipped the check. **The one thing it never degrades on is a worktree whose `.git` points at a *different* repository** — that is a sign of tampering, not of breakage, so it deletes nothing at all.

**You can run it while continuo is running.** It makes continuo let go of the issue first: if the issue is still in a working state, it parks the Status at `tracker.failure_state` (`Blocked` by default; use `--park` to send it somewhere else), then waits for the pane to close before deleting anything. **If the pane does not close, nothing is deleted.**

**If it stops after parking, the Status stays at the parked value.** continuo does not move it back — the value it came from is a working state, so restoring it could have continuo pick the issue up again on the spot. **It tells you so in one line**; whether to move it back is your call on the kanban board.

**If continuo is not running, it still checks the panes before deleting.** The lock file is `.continuo_state/continuo.lock` in the directory that holds `WORKFLOW.md`, so **pass `abandon` the same directory you started continuo from** (it looks at the current directory when you leave it out). Pass another directory and it stops, saying the continuo in that directory has not started yet. **A live pane on that worktree stops the deletion**, whatever the lock file says.

**It leaves the Status where it is.** continuo cannot tell whether you are dropping the issue for good or rewriting it and filing it again, so **that call is yours to make on the kanban board.** If you already know, pass it: `--to "Ice Box"`.

**You cannot undo a start from the kanban board alone** — which is why this command exists.

| What you would reach for | What actually happens |
| --- | --- |
| Move it back to `Ready` | **Nothing stops.** `Ready` is one of the working states, so continuo carries right on — and since it is also the state issues are picked up from, **the issue can simply be started again** |
| Move it to `Done` | **Claude Code gets restarted.** Before cleaning up, continuo checks that the run left a comment on the issue; if there is none, it resumes the session and asks the agent to write one. **An issue you started by mistake has no work to report** |

### Configuration

`continuo init` writes three files. **Only `WORKFLOW.md` is config** (plus an optional `WORKFLOW.local.md` you make by copying `WORKFLOW.local.md.template`, below). The front matter at the top holds the config; the body below it holds the part of the agent's brief that is yours to write.

**To keep `WORKFLOW.md` shared with your team and still change a few values for yourself** (your weekly rate-limit margin, for example), put a `WORKFLOW.local.md` next to it. It uses the same format, and only what you write in it is overridden. Without it, nothing changes. `continuo init` places a sample, `WORKFLOW.local.md.template`, holding a table of weekly margins by the number of days left until the weekly reset; copy it with `cp -n WORKFLOW.local.md.template WORKFLOW.local.md` (not `mv`, which silently overwrites an existing `WORKFLOW.local.md`) and restart continuo for it to take effect. See [docs/FAQ.md](docs/FAQ.md) (Japanese) for how the two files are layered.

**The second file, `continuo-ci.yaml`, is not config** — continuo never reads it. It is a sample GitHub Actions workflow that fails pull requests whose review results were never posted. Review it, then move it to `.github/workflows/`. continuo works fine if you don't. Its second line picks which pull requests it checks: `CONTINUO_REVIEW_GATE_SCOPE: all` (the default) checks every pull request; change it to `continuo` if people also open pull requests by hand, and only pull requests from continuo's branches (`continuo/…`) are checked — the rest pass without review results.

Most of the brief lives inside the continuo binary and is refreshed whenever you upgrade. It comes in two parts: a system prompt (a flowchart of the whole job and a table of which skill to use where), and the procedures themselves, shipped as the skills of the plugin `continuo-agent-procedures` (in this repository under [`plugins/continuo-agent-procedures/skills/`](plugins/continuo-agent-procedures/skills/); continuo writes them out to `.continuo_state/plugins/` in the directory where you started it, every time it starts Claude Code). The body is appended to the end of the system prompt under `# このプロジェクトの決まり`, and the same body goes into the first prompt as well (the built-in brief is written in Japanese). Run `continuo prompt --show` to read the system prompt and the first prompt that get sent; it does not print the skills. (The section that attaches comments people wrote since the last run is built from the issue comments right before sending, so it does not appear there.)

The front matter at the top is the configuration. These four are the ones you will actually touch:

```yaml
tracker:
  provider:
    owner: octocat                # your GitHub account
    project_number: 3             # the kanban board number
agent:
  max_concurrent_agents: 2        # issues running at once
claude:
  turn_timeout_ms: 3600000        # give up after this long with no sign of progress
```

`turn_timeout_ms` is **not** a cap on how long a turn may take. As long as herdr reports the agent as `working`, a single instruction can run for hours. continuo gives up only when no hook has arrived from Claude Code for this long and the agent is not `working`.

**Do not write things like "write `CONTINUO-STATUS: review` when you are done" or "commit and push before that" in the body.** They already live in the brief built into the continuo binary.

**Write how your project works in the body, below the front matter.** The template already ships with sections for how to run tests, how you want reviews done, which language to write in (`continuo init` fills it in from the language it was using on screen, or from `--language` when given — change or delete it), and so on. Delete any you do not need. **continuo still runs with an empty body.** The same body is sent for every repository on the kanban board, so keep only rules that hold across the kanban board here and put rules that differ per repository (test commands, the base branch, and so on) in that repository's `CLAUDE.md` or the like. The template ships with the sentences that point agents there (a `WORKFLOW.md` made with v0.3.2 or earlier does not have them; paste the samples from [docs/upgrading.md](docs/upgrading.md)).

```bash
continuo prompt --show            # the system prompt and the first prompt that get sent (built-in + your body, minus the section that attaches people's comments; the skills are not printed)
continuo prompt --show --builtin  # the built-in part only
```

Restart continuo after editing it. It does not reload while running.

## How it works

continuo asks herdr to send a prompt and wait; herdr watches the pane and returns once the agent goes `idle`, `done`, or `blocked`. It talks to herdr over its socket directly, in JSON — it does not shell out to the `herdr` command.

1. continuo starts an issue and sets its Status to `In Progress`
2. It creates a worktree, starts Claude Code in a herdr pane, and sends the prompt
3. **herdr reports that the agent has settled**
4. **Claude Code's `Stop` hook confirms it.** The turn is over once `background_tasks` has nothing left to wait for (a watch on a published Artifact, which never ends on its own, does not count) and nothing new starts for a few seconds
5. continuo reads the transcript; a `CONTINUO-STATUS:` line moves the Status
6. If the issue is still in a working state, it sends the next turn (up to `agent.max_dispatch_turns`, 20 by default)

**The kanban board is the only source of truth.** An agent saying it is finished means nothing until the Status has actually moved.

## Project status

**One issue has now been driven end to end on real hardware** — picked up from `Ready`, worked on in a herdr pane, moved to `Done`, and the worktree and branch cleaned up. The walkthrough for trying it yourself is in [docs/trying_it_out.md](docs/trying_it_out.md).

**While it is on v0.x, the configuration format may change.** The front matter in `WORKFLOW.md` rejects unknown keys, so **removing or renaming one will stop older config files from starting.** Any such change goes in the release notes.

**The CLI speaks English.** `continuo doctor`, the command output and the dashboard all follow `language` in `WORKFLOW.md` — `auto` by default, which reads `LANG` and falls back to English when it says nothing. Run `continuo init --language en` (or `ja`) to write that language into a new `WORKFLOW.md` from the start, regardless of `LANG`.

**These are still Japanese only:** the installer's prompts, the `WORKFLOW.md` template `continuo init` writes (front matter comments and body alike), the built-in prompt sent to the agent, the comments continuo posts on your issues, and every document except this file.

## Learn more

| | |
| --- | --- |
| **Why it is built this way** (start here) | [docs/plans/continuo_design_slim.md](docs/plans/continuo_design_slim.md) |
| The full record: reasoning, measurements, rejected alternatives | [docs/plans/continuo_design.md](docs/plans/continuo_design.md) |
| Use case specifications (RUCM) | [docs/spec/usecases/](docs/spec/usecases/) |
| **How one issue is driven end to end** | [docs/agent_life_cycle.md](docs/agent_life_cycle.md) — the status transitions, how the agent gets its previous conversation back, and how a status taken over by GitHub automation is put back (Japanese, with diagrams) |
| **Problems that come from the shape of the design** (read before changing code) | [docs/bug_details.md](docs/bug_details.md) — the seven that keep biting, and what to watch for when you touch them (Japanese) |
| **When it does not work** | [docs/FAQ.md](docs/FAQ.md) — look up the message you saw (Japanese) |
| **After upgrading to a new version** | [docs/upgrading.md](docs/upgrading.md) — which settings were added, what happens if you leave them out, and how to check (Japanese) |
| **Development and testing** | [CONTRIBUTING.md](CONTRIBUTING.md) |
| Third-party software in the binary | [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) |

## The specification it follows

symphony is OpenAI's published specification for coding agent orchestrators (Apache-2.0). continuo implements it. The text lives at [SPEC.md](https://github.com/openai/symphony/blob/main/SPEC.md) and is **not vendored into this repository**.

The specification assumes an orchestrator talking to Codex's app-server over stdio. continuo substitutes Claude Code running in a herdr pane. The `MUST` clauses it cannot honour, and what it does instead, are listed under "8. symphony の仕様と異なるところ" in [docs/plans/continuo_design.md](docs/plans/continuo_design.md).

## License

**MIT** — see [LICENSE](LICENSE).
