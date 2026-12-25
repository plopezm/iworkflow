# iworkflow

> 🇪🇸 Versión en castellano: [README.es.md](README.es.md)

**iworkflow is an ADE (Agentic Development Environment)**: a self-hosted web app to launch, follow and review several AI coding agents in parallel. Instead of editing files yourself, you manage **tasks**: each one runs an agent in its own git worktree, and you review the diff before anything reaches your branch.

<p align="center">
  <img src="docs/media/task-graph.gif" alt="iworkflow task graph: chained tasks wait for their predecessors, and a merged task starts its successors automatically" width="1100" />
  <br />
  <sub>Chain tasks on a board; when one is merged, the tasks that depend on it start on their own.</sub>
</p>

> **Status:** early and actively developed. It runs on your own machine, has no user accounts (only an optional access token for network access) and is source-available (PolyForm Shield 1.0.0), not OSI open source. See [License](#license).

## Highlights

- **Parallel agents, one place**: launch and steer `gentle-shell`, `pi`, `claude`, `cursor` or `agy` side by side.
- **Isolated by design**: every task gets its own **git worktree**, so agents never overwrite each other.
- **Review, don't redo**: when an agent finishes you read its diff and either merge it (`merge --no-ff`) or discard it.
- **Multi-project tasks**: one task can edit several repositories at once, each in its own worktree and branch; [how it works](docs/multi-project.md).
- **Task graph**: chain tasks on a board; a task starts by itself once its predecessors are merged.
- **Usage limits at a glance**: a usage bar shows your Claude and Codex five-hour and weekly windows, and tasks stopped by a limit resume when it renews.
- **Task hooks**: run scripts or agent prompts before or after a task starts or finishes, per project.
- **btw side questions**: ask about a task's context in a read-only window that never enters the agent's conversation (Claude, pi and gentle-shell runtimes). Each window is a conversation: follow-ups go in the same window and see only its own context. The conversations are kept with the task, survive a restart, and are listed under Actions → btw questions; [how it works](docs/btw.md).
- **Bots**: configurable agents with their own memory (SQLite and RAG), markdown and script skills, schedules, a reversible change history and a chat. They work only inside an assigned directory: leaving it, or a sensitive web action, asks you first; [how it works](docs/bots.md).
- **Work summaries**: pick two dates and get a concise Markdown report of the tasks finished or in progress, with Jira/MR links, viewable and downloadable as PDF; [how it works](docs/summaries.md).
- **Integrated**: GitLab / GitHub (MR/PR and CI status), Jira Server / Data Center and Engram memory.
- **Mobile-first**: check progress, answer an agent's question and merge from your phone (through Tailscale).
- **Relay mode**: run a task on another PC through a small headless node (`irelay`) and use it as if it ran on yours; [how it works](docs/relay-how-it-works.md).
- **Tabbed IDE-like workspace**: board, task, diff, terminal and file editor as draggable, splittable tabs, plus voice dictation for prompts.
- **Content search**: type in the project tree to keep only the files with matches (literal by default, with case, regex and whole-word toggles, ripgrep with a Go fallback); open a hit and the file jumps to it with `Ctrl+F`, `F3` / `Shift+F3` or the arrows to move between matches.
- **Your look**: color scheme, color themes, glass panels with adjustable transparency and blur, rounded chat bubbles and a translucent desktop window, all saved on the server; [how to change it](docs/appearance.md).
- **Desktop app**: an Electron installer for Linux, macOS and Windows wraps the same server.

iworkflow imposes no workflow: each agent uses the configuration and plugins you already have installed, plus the project's `AGENTS.md`. Under the hood agents are driven over RPC (or ACP / stream-json, depending on the runtime). It is built with Go (`net/http` + `chi`), SSR with `templ` and `htmx`, Tailwind CSS, `sqlc` and SQLite.

## Quick start

```bash
git clone https://github.com/plopezm/iworkflow.git
cd iworkflow
make dev                    # https://127.0.0.1:9000 (self-signed: accept the browser warning once)
```

You need `git`, Go, `templ`, `tailwindcss` and at least one agent CLI installed and logged in. Then register a workspace, write a prompt, follow the agent live, review the diff and merge. The full walkthrough is in [Getting started](docs/getting-started.md).

> **Security:** iworkflow is protected only by an optional access token and launches agents that run commands as your user. Do not expose it to untrusted networks.

<p align="center">
  <img src="docs/media/task-review.gif" alt="iworkflow task review: launch an agent, follow it live, review its diff and merge it" width="1000" />
  <br />
  <sub>One task end to end: launch, follow the agent live, review the diff, merge.</sub>
</p>

## Server, desktop app and relay node

Every release (tags `v*`) publishes three artifacts for Linux x86_64, Windows x86_64 and macOS (Apple Silicon and Intel; the macOS builds are best-effort):

- **Desktop app** (an AppImage, `.exe` or `.dmg` named `iworkflow-<version>-…`): the installer. It runs the server and shows it in a window.
- **Headless server** (`iworkflow-server-<version>-<os>.tar.gz` or `.zip`): the same web server with no window, which never opens a browser. The archive holds the `iworkflow-server` binary, `site/` and the speech libraries. Details in [Production](docs/production.md#headless-server).
- **Relay node** (`irelay-<version>-<os>.tar.gz` or `.zip`): the static `irelay` binary of [relay mode](#relay-mode), with nothing to install.

### Which binary is which

There are three programs. The desktop app is not a fourth one: it is a window around `iworkflow`.

| | `iworkflow` | `iworkflow-server` | `irelay` |
|---|---|---|---|
| What it is | The web server | The same web server | A relay node that runs tasks for another PC |
| Where you get it | Inside the desktop app; `make build` | `iworkflow-server-*` archive; `make server` | `irelay-*` archive; `make irelay` |
| Web UI | Yes | Yes | No |
| Opens a browser | Yes, unless `--no-open` | Never | No |
| Database and settings | `~/.iworkflow` | `~/.iworkflow` | None; only its certificate, in `~/.irelay` |
| Default address | `127.0.0.1:9000` | `127.0.0.1:9000` | `:9443` (all interfaces), mutual TLS |
| Needs alongside it | `site/`, speech libraries | `site/`, speech libraries | Nothing else in its folder; `git` and the agent CLIs on the machine |

- **On your own PC**, use the desktop app (or `iworkflow` from a source build).
- **On a machine you reach from other devices**, use `iworkflow-server`.
- **On a PC that only lends its power to your iworkflow**, use `irelay`.

`iworkflow` and `iworkflow-server` share the data folder, so run only one of them at a time on a machine. A saved network setting can change their address; `--addr` overrides it. `irelay --version` prints the relay protocol version, not the release version.

To serve the web UI from a machine without a desktop, start the headless server on an address the other devices can reach:

```bash
./iworkflow-server --addr 0.0.0.0:9000
```

It prints a link with the access token. The other devices open it over HTTPS; the certificate is self-signed, so accept it once. See [Access from other devices](docs/configuration.md#access-from-other-devices).

## Relay mode

Run a task on another PC and use it as if it ran on yours. One iworkflow is the **master**; every other PC runs **irelay**, a small headless **node** with no interface. The master dials each node over HTTP/2 with **mutual TLS**: each side pins the other's certificate fingerprint. It sends the node the committed code as a git bundle, the agent runs in the node's terminal, and when the task finishes the node commits its work and the master keeps a copy under `refs/relay/<node>/<task>`. Credentials never leave the master, and a node never talks to origin.

How it works, in short (the step-by-step walkthrough is in [How relay mode works](docs/relay-how-it-works.md)):

1. You create the task and choose a node in **Run on**. Some tasks are refused before anything is created on the node: chat mode, images, multi-project, related projects, or an agent other than Claude Code.
2. When you start it, the master prepares the base branch (fetching `origin` first when the base is `origin/...`) and sends the committed code to the node as a git bundle. The node creates the task's worktree.
3. The agent runs in the node's terminal. The terminal you see is that session, streamed over the connection.
4. While it runs, the file tree, the files, the changes and the diff are read from the node. Only the agent on the node can change its files. Hook and notification events come back to the master.
5. When the task finishes, the node commits its pending work and the master keeps a copy under `refs/relay/<node>/<task>`.
6. Only after the master holds that copy does the node remove the task's worktree and branch, and only if the branch is unchanged and the worktree is clean.
7. If the node is offline, the task shows **Pending sync** and the master retries every 30 seconds, even across restarts.
8. You review and merge on the master, from its copy. The node is no longer needed for that.

Setup in brief:

1. Build with `make irelay` (or `make irelay-cross` for Linux, macOS (Apple Silicon and Intel) and Windows) and copy the binary to each node.
2. On the node, start `irelay --root <folder> --master-fingerprint <master fingerprint>`, with the master fingerprint copied from **Settings → Integrations → Relay nodes** in iworkflow. It prints its own fingerprint.
3. In iworkflow, open **Settings → Integrations → Relay nodes → Add node** and enter the name, the `host:port` and the node's fingerprint.
4. In the task form, under **Advanced options**, choose the node in **Run on**.

The limits of this version: remote tasks run in Terminal mode only, and only Claude Code, pi and gentle-shell run on a node (cursor and agy do not, and chat mode is not supported there); agent logins are configured by hand on each node; multi-project tasks, images and related projects are refused on a node; mixed operating systems have only been compiled, not run. The full setup, security model and limits are in [Relay mode](docs/relay.md).

## Learn more

| Topic | What you will find |
|---|---|
| [Getting started](docs/getting-started.md) | Requirements, first workspace, first task, review and merge |
| [Workspace, board and lifecycle](docs/workspace.md) | Tabbed workspace, task graph, task states, [usage limits](docs/workspace.md#usage-limits), [task hooks](docs/workspace.md#task-hooks) |
| [Multi-project tasks](docs/multi-project.md) | One task across several repositories: when to use it, how to create it, what the agent sees, and how review, merge, GitLab/GitHub and Jira fit in |
| [Agent modes: Chat and Terminal](docs/agent-modes.md) | How a task shows its agent as a chat or as the agent's own terminal, and how to choose the mode |
| [btw side questions](docs/btw.md) | Ask about a task without touching its conversation: the `/btw` window and its follow-ups, the list of conversations, shortcuts, what is deleted and the limits |
| [Bots](docs/bots.md) | Agents with their own memory, skills and schedules, confined to a directory: providers, permissions, the web-read rule, memory, skills, schedules, change history and undo, chat, and the limits |
| [Appearance](docs/appearance.md) | Color scheme and themes, panel and window transparency, blur, chat bubbles, accent glow |
| [Work summaries](docs/summaries.md) | Generate a Markdown report of the tasks finished or in progress between two dates, with Jira/MR links, and view or download it as PDF |
| [Integrations](docs/integrations.md) | GitLab and GitHub, Jira, Gentle AI profiles and models, Engram memory |
| [Configuration](docs/configuration.md) | Environment variables, data folder, logging, voice dictation, HTTPS, agent runtimes, network access |
| [Production](docs/production.md) | Release build, the three artifacts, running the headless server and deploying it |
| [Desktop app](docs/desktop.md) | Electron installer, updates and release workflow |
| [Mobile and Tailscale](docs/mobile.md) | Using it from your phone, safely |
| [Relay mode](docs/relay.md) | Running a task on another PC: building and starting the `irelay` nodes, adding them in Settings, the security model and the limits |
| [How relay mode works](docs/relay-how-it-works.md) | The life of a task on a node, step by step: what travels, what is stored where, and what happens when something fails |
| [Development](docs/development.md) | Make targets, tests and recording the GIFs |
| [Architecture](ARCHITECTURE.md) | Code map: modules, runtimes, persistence, frontend |
| [Project rules](AGENTS.md) | Coding and process rules for contributors and agents |

## License

Copyright 2026 Pablo López (plopezm). Licensed under the [PolyForm Shield License 1.0.0](LICENSE).

You may use, modify and distribute iworkflow freely, including inside companies and for commercial work, but you may not use it to provide a product that competes with it (for example, reselling it or offering it as a hosted service). This is a source-available license, not an OSI-approved open-source one.

Bundled third-party assets keep their own licenses: xterm.js (MIT) and highlight.js (BSD-3-Clause) in `web/static/vendor/`, and the Instrument Serif and Martian Mono fonts (SIL OFL 1.1) in `web/static/fonts/`. Go dependencies are declared in `go.mod`; see [NOTICE](NOTICE) for attributions.

## Support the project

<p align="center">
  <a href="https://buymeacoffee.com/plopezm" target="_blank" rel="noopener">
    <img src="https://img.buymeacoffee.com/button-api/?text=Buy%20me%20a%20coffee&emoji=%E2%98%95&slug=plopezm&button_colour=FFDD00&font_colour=000000&font_family=Cookie&outline_colour=000000&coffee_colour=ffffff" alt="Buy me a coffee" height="50" />
  </a>
</p>

If iworkflow saves you time, you can buy me a coffee at **[buymeacoffee.com/plopezm](https://buymeacoffee.com/plopezm)**. Thank you! ☕
