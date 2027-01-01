# Bots: agents with memory, skills and schedules

> 🇪🇸 [Versión en castellano](es/bots.md) · [← README](../README.md)

A **bot** is an agent you configure once and then talk to. It calls a language model directly through an API (or through the Claude Code CLI on this machine), keeps its own memory in SQLite, has skills it can read or run, runs schedules you give it, and works **only inside the directory you assign**. Delivery is the web app itself: results appear in the app, in the bot's history, or through `http_request`. There is no chat-app gateway (Telegram, Discord, Slack).

> **Trust:** inside its directory a bot reads and writes without asking, and runs commands without asking only under the Linux sandbox (see [Limits](#limits)). Treat it like a script you run as your user. Anything outside that directory, and any sensitive web action, asks you first (see [Directory and permissions](#directory-and-permissions) and [Web reads](#web-reads)).

## Quick path

1. Open **Bots → Providers** and add a provider: an API key, a local server or your Claude Code or Codex login.
2. Open **Bots → New bot**: name, chat provider and model, the directory it may use, and its toolsets.
3. Open the bot and chat with it. Its **Memory**, **Skills**, **Schedules** and **Change history** tabs show what it keeps and does.

The **Bots** entry sits in the top menu, right below the board. Its list has three tabs: **Providers**, **Permissions** (requests waiting for you, decisions and active grants) and **Web search**. **Permissions** is also in the sidebar's **System** group. A bot's page has six tabs: **Memory**, **Skills**, **MCP servers**, **Schedules**, **Change history** and **Chat**. Its page also lists the **network exceptions** of the bot.

## Providers

A provider is a connection to a model. A bot picks a chat provider and a model from it, and optionally an embeddings provider and model for its memory. There are three kinds:

| Kind | Chat | Embeddings | Secret |
|---|---|---|---|
| **OpenAI-compatible** (OpenAI, Ollama, LM Studio, any server with that API) | yes | yes | optional API key or token, sent as `Authorization: Bearer` |
| **Anthropic API** | yes | no | API key (the public API is used when no base URL is given) |
| **Claude Code on this machine** (your own login) | yes | no | none: the CLI keeps your login |
| **Codex on this machine** (your own login) | yes | no | none: the CLI keeps your login |

Notes:

- The OpenAI-compatible base URL must be `http` or `https`. A local model is just a base URL, for example `http://127.0.0.1:11434/v1` for Ollama.
- A **subscription token of Anthropic is retired**: it is no longer sent, and a bot that uses such a provider cannot chat. Use a **Claude Code** provider to run on your Anthropic subscription.
- **Claude Code** runs the `claude` CLI found on the `PATH` in print mode, with the login it already has. Its tools, MCP servers and hooks are disabled, and the tool calls of the bot are emulated through a JSON prompt, which is less reliable than native tool calling. Each call has a 5-minute timeout and at most two run at once. The bots module always looks for `claude` on the `PATH`; `IWF_CLAUDE_BIN` does not change it (see [Configuration](configuration.md#environment-variables)).
- **Signing in to a Claude Code provider is automatic.** Saving a Claude Code provider while the `claude` CLI has no login starts `claude auth login --claudeai` on the machine that runs iworkflow: the browser opens there, and the provider row shows the link the CLI printed. If the CLI asks for a code, a field appears to paste the code the browser shows. The row shows one of these session states: *Signed in*, *Not signed in*, *Signing in…*, *Sign-in failed or timed out* (offered again), or *The CLI is not installed on this machine*. A signed-in CLI starts nothing. A sign-in stops after 5 minutes, when you cancel it, or when iworkflow shuts down. Only one sign-in runs per CLI at a time. iworkflow never reads, stores or sends the subscription token: the CLI keeps it, and the link, the code and the account email are never logged or shown.
- **Codex** runs the `codex` CLI found on the `PATH` non-interactively (`codex exec`, read-only sandbox, ephemeral, in an empty folder) with the login it already has (`codex login`). Its tools are switched off with `--disable` feature flags: shell, unified exec, apps, plugins, hooks, browser, computer use, image generation, view image, goals and sleep. Its web search is disabled, and its user config and execpolicy rules are ignored, so no MCP server from `config.toml` is loaded. API keys (`OPENAI_API_KEY`, `CODEX_API_KEY`, endpoint overrides) are removed from its environment; `CODEX_HOME` is kept so the login is found. Each call has the same 5-minute timeout and the same two-at-a-time limit as Claude Code, and tool calls are emulated through a JSON prompt in the same way. **Not verified:** the feature names were checked against `codex features list` (CLI 0.180.0), but no model call was made to see the switches take effect. Skills read from `CODEX_HOME` and the built-in instructions of the CLI are not switched off by any feature, and the CLI reports no token usage in this mode, so usage is not counted.
- **Signing in to a Codex provider is automatic too.** Saving a Codex provider while the `codex` CLI has no login starts `codex login` on the machine that runs iworkflow: the browser opens there, and the provider row shows the link the CLI printed. The CLI takes no pasted code, so no code field appears. The session states, the 5-minute limit, the cancel and the one-sign-in-per-CLI rule are the same as for Claude Code.
- **An API key is not a subscription session.** `codex login status` answers on stderr. Only a ChatGPT login (`Logged in using ChatGPT`) shows as *Signed in*. A login with an API key (`API key configured - ...`) shows as *Not signed in*, and the sign-in is offered. Chat calls still use whatever login the CLI holds, so a stored API key answers them. Whether a browser sign-in replaces a stored API key was not observed.
- The CLI is looked up on the `PATH` for both the chat calls and the sign-in, as above. The subscription kind has no key, credential or base URL field. A key or base URL left in those hidden fields (typed before you switched the kind) is ignored and not stored, so the switch is never refused for them. A subscription token is different: a switch that still names it is refused, so choose the API key credential first, and the token is dropped then. The stored key of an API provider is dropped when you switch it.
- **A failed Codex call says why, when the CLI says why.** A rate limit, a quota or usage limit, an unknown model or a rejected flag is named in the error, with the exit status. The reason is a fixed text: neither the CLI's own error line nor your prompt is shown. Any other failure shows only the exit status.
- **The providers screen reads the sign-in state of each CLI once**, for all the providers of that kind, and reads the kinds at the same time. It waits at most 4 seconds: a CLI that has not answered by then is ended and its provider shows as failed, with the reason; the other rows keep their state.
- Credentials are stored **in clear text** in the database, as the trade-off for keeping them usable. They are never shown in the screens or written to the logs. An empty secret field keeps the stored one, **unless you change the base URL**: the stored key is never sent to a different address, so you must type it again.

## Creating a bot

The bot form has these fields:

| Field | Rule |
|---|---|
| Name | Required, up to 80 characters |
| System prompt | Up to 20,000 characters; sent with every chat turn and every run |
| Chat provider and model | Both required |
| Effort | Optional: **Low**, **Medium** or **High**; **Provider default** (empty) keeps the provider's default |
| Embeddings provider and model | Optional; set both or neither. Only OpenAI-compatible providers offer embeddings |
| Assigned directory | Required, an absolute path. It is saved cleaned. The bot's files and commands live here. It cannot be the app data folder, contain it, or lie inside it: such a bot is not saved |
| Toolsets | Checkboxes, below. A bot has only the ones checked |
| Status | **Active** or **Paused**. A paused bot never runs its schedules |

Toolsets:

| Toolset | What it enables |
|---|---|
| `memory` | Save and edit its own memories |
| `session_search` | Search its past conversations |
| `skill_manage` | Create and edit its own markdown skills |
| `cronjob_manage` | Create, list, edit, pause, resume, run, stop and delete its schedules |
| `notify` | Send a notification to the app |
| `integrations` | List and run the actions of the configured integrations. Reads run at once; writes wait for your approval on the Permissions screen. Off by default. `list` accepts `integration` to show one. The Permissions screen shows the full arguments of a pending write. Providers: GitHub, GitLab and Jira, with the credentials saved in the app |
| `workspaces` | List the registered workspaces, and register the git repository of an existing folder as one. Listing runs at once; registering waits for your approval. Off by default. See [Creating workspaces and tasks](#creating-workspaces-and-tasks) |
| `tasks` | List the unfinished tasks; read the state, the last messages and the diff of one; create a task, start a task in backlog, and send a correction to a task with a live agent. Reads run at once; creating, starting and sending wait for your approval. Off by default. See [Creating workspaces and tasks](#creating-workspaces-and-tasks) |
| `knowledge` | Add texts, web pages, files and folders of its directory or of its assigned workspaces, and issues and pull requests read through the integrations, as sources that `memory_search` finds; list them and remove one. Off by default. A web page is read with the same guarded fetch as `web_fetch`. See [Knowledge](#knowledge) |
| `http_request` | HTTP requests (see [Directory and permissions](#directory-and-permissions)) |
| `skills` | Read its markdown skills (`skills_list`, `skill_view`) |
| `skill_scripts` | Run its script skills (`skill_run`) |
| `fs` | Read, write and edit files in its directory and in the workspaces assigned to it (`read`, `write`, `edit`) |
| `bash` | Run shell commands in its directory |
| `web` | Search the internet and fetch pages (`web_search`, `web_fetch`) |

## Directory and permissions

Every bot has an assigned directory, and the bot's tools cannot leave it without your permission. The check is made by iworkflow, not by the model or the prompt:

- File tools (`read`, `write`, `edit`) and `bash` work inside the directory. Paths are resolved first (symbolic links and `..` included), so the real location decides.
- The app data folder is never reached by the file tools or by knowledge sources: a path there is refused, and nothing is asked, even with your permission. The data folder holds the bots' databases and tokens. A directory that is, holds or lies inside the data folder grants nothing at any use, also for a bot saved before this rule: change the bot's directory and save the bot. Saving a bot without changing its directory (pausing it, renaming it) is still allowed.
- The directory is pinned to the real path it had when you saved the bot. While its configured path still leads to that folder, the bot works there. A folder replaced by a link, moved or deleted grants nothing: the file tools, `bash`, skill runs and the run prompt all refuse it, and the bot reports that you must save it again. Save the bot again after moving the directory or relinking it. A bot saved before this rule has no record yet; its first use records the folder its path leads to then.
- Anything that would leave the directory **waits for you** in **Bots → Permissions**. The exception is a workspace you assign to the bot (see [Workspaces](#workspaces)). A chat also shows the pending requests of its bot. Choose:
  - **Allow once**: this request only. For `http_request`, it covers only the same body, `Accept` and `Content-Type`; the screen shows what it covers, with the body reduced to its length and digest (never its text). It is spent when the request is sent: two simultaneous sends cannot both use it, and a dropped connection does not give it back. A one-time answer stored before the body and headers were part of it covers any body and headers of the same method and URL, once: allow the request again to bind it to the exact body.
  - **Allow always**: for a path, that path and everything under it, until you revoke it. For a command, the exact command line. For `http_request`, the method and the URL, with any body and headers.
  - **Deny**.

  Without an answer, the request is denied. Active grants are listed in the same tab, and **Revoke** makes the bot ask again. Every decision is recorded.
- `bash` runs with the bot's directory as its working directory. On Linux with a working **bubblewrap** sandbox the directory appears inside the sandbox as `/bot`, `HOME` is `/bot`, only that directory and `/tmp` are writable, and there is no network: a sandboxed command shares the machine's network, so it could reach the app itself, and `allow_network` is refused. Use `http_request` for web requests. Such commands run without asking.
- **Without an OS sandbox, `bash` never runs freely:** each command asks for permission first (see [Limits](#limits)).

## Workspaces

In a bot's settings, **Workspaces it can see** lists the registered workspaces. Tick **See** to let the bot read a workspace, and **Write** as well to let it change files there. Read-only is the default. A workspace that is not ticked stays outside the bot, as before: reaching it waits for your permission.

- A workspace that is the bot's directory or lies inside it has full access, files and shell, whatever its mode. The bullets below are about the workspaces outside the directory.
- The access applies to chats and to scheduled runs. The prompt tells the bot which workspaces it can see and in which mode.
- The bot stores the workspace id, not its path. Only the real path recorded at assignment is granted: assign a moved workspace again. A deleted one stops being visible at once.
- A workspace whose folder is missing is listed as refused and grants nothing. When an assignment stops granting, the log names the workspace and why.
- Saving the bot and saving its workspaces are two steps. If the second fails, the message says the bot was saved; save the workspaces again. When the workspaces cannot be read, the editor is not shown, so a resubmit cannot clear them.
- A workspace that is, or contains, the app data folder or your home folder, or that lies inside the app data folder, cannot be given to a bot. The app data folder holds the bots' databases and tokens.
- The file tools (`read`, `write`, `edit`) judge the real path of each file, with symbolic links and `..` resolved. Write and edit work only in a writable workspace.
- The file tools always ask you on the Permissions screen before they read a secret file in a workspace, even a writable one. Names are compared without regard to case: `.env*`, `*.env`, anything under `.git`, `.docker/config.json`, `credentials*`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.ppk`, `*.jks`, `*.keystore`, `id_rsa*`, `id_dsa*`, `id_ecdsa*`, `id_ed25519*`, `.netrc`, `.npmrc`, `.pypirc` and `.git-credentials`. Public keys (`*.pub`) are not secret.
- Outside the bot's directory, only the file tools (`read`, `write`, `edit`) reach an assigned workspace, at its real path (for example `/home/you/projects/app`), as the prompt lists it. Read-only unless Write is on. A bot without the file tools is not told about it.
- Outside the bot's directory, shell commands (`bash`) do not reach an assigned workspace only when the command runs in the operating-system sandbox. Without a working sandbox, a command you approve is not confined: it can read and write that workspace. Approve a command only if you accept that.
- A workspace folder replaced by a link after you assigned it grants nothing: the file tools judge its real path on every action, and only the path recorded at assignment is granted. The check and the open are still two steps, so a link swapped in between them can be followed; that window is short and needs write access to the folder's parent directory. Assign the workspace again after moving or relinking it.

## Creating workspaces and tasks

With the `workspaces` and `tasks` toolsets a bot works with the app's workspaces and tasks. Both are off by default.

- **Reads run at once:** the registered workspaces, the unfinished tasks (optionally of one workspace), the state of one task (title, status and failure), its last agent messages (`result`) and its diff (`diff`, the whole diff or one file). Results are bounded and paged: a text that is longer than one page says which page it is, and a diff that the app cut says so. The contents of protected files (dotenv files, keys, credentials) are left out of diffs with a note.
- **Writes wait for you** on the Permissions screen. Each approval covers one exact request:
  - **Registering a folder.** The folder must already be a git repository. The app registers its repository root, and refuses before asking a root that is or contains the app data folder or your home folder, that lies inside the data folder, or that is registered already. **Allow always** covers only that repository.
  - **Creating a task.** **Allow always** covers only that workspace, and creating does not start the task.
  - **Creating a task and starting it.** One approval, shown as a start that will run an agent. Its detail shows the whole prompt. An allow-always answer for a plain create does not cover it. **Allow once** only: see below.
  - **Starting a task.** Only a task in backlog. Its detail shows the prompt the agent will receive. The approval stops matching when the title or the prompt changes. **Allow once** only.
  - **Sending a correction.** Only to a task with a live agent: an idle agent takes it as a new prompt, a working one queues it. The detail shows the whole message. A message longer than 4000 characters is refused, not cut. **Allow once** only.
  - **Agent actions are allow-once only.** A create-and-start, a start and a correction run an agent, so the Permissions screen does not offer **Allow always** for them, and a stored always grant does not cover them. Each one needs its own answer. Their summary begins with "Will run an agent in" and the repository root, then the task and the workspace names, cut to a fixed length.
- A start runs an agent in the task's own worktree, and a correction makes the agent work again. No tool merges, finishes, discards, deletes, edits, resets or aborts a task.
- Reviewing a task: the bot reads its result and diff, gives its verdict in its own answer, and asks for changes with a correction. It does not close the task.
- Titles, prompts, names and paths come from outside: the bot reads them as data, and hidden characters are shown as escapes. Fields the bot does not get (node, images, agent overrides, limits, priority) are refused, and the defaults apply.
- In a scheduled run, a pending write stays pending and the run goes on (see [Directory and permissions](#directory-and-permissions)).

## MCP servers

A bot can use MCP servers you add to it. Each enabled server is one more integration behind the `integrations` tool (which needs its toolset): `list` shows its tools as read or write, and `run` calls one.

- **Remote:** an `https` address of a streamable HTTP server (plain `http` only for a loopback host). An optional token goes in one header, `Authorization` by default; a bare token is sent as `Bearer <token>`. The app does not reach its own addresses, does not follow redirects, and ends each call at a timeout.
- **Local:** a command the app starts on this machine, without a shell, in its own folder under the app data folder, never in the bot's directory. The command is a program name from the `PATH` or an absolute path, never a relative path, and a command whose file lies in the bot's directory or in a workspace the bot can write is refused. A relative path in the arguments resolves in that folder, where the bot cannot write (the screen says so); an absolute path in the arguments is your choice. The arguments are one per line: spaces stay part of an argument, an empty line between two arguments is an empty argument, and the empty lines at the end are not arguments. The screen shows the whole command and its arguments, and a control confirms it. It gets the app's `PATH` and only the environment values you declare: the app's own variables, and any `IWF_` name, are never given. You confirm it when you add it, and again when you change its command or arguments.
- **Tools are writes** unless you mark them as read. A write waits for your approval on the Permissions screen, and the approval shows the exact arguments the server receives. Allow always covers that server as it is now: any edit to its URL, token, auth header, command, arguments or environment values, and removing it and adding it again, stops the grant from applying. Changing its URL, command, arguments or environment values also clears its read marks, so every tool is a write again.
- You manage them on the bot's **MCP servers** tab: add a server, edit it, disable it, remove it, or **Test connection**. A test lists the server's tools with their access, and you mark the read ones there; the marks survive an edit that keeps its URL, command, arguments and environment values. A bot whose **Integrations** toolset is off gets none of its servers, and the tab says so.
- The token and the environment values are kept in the bot database, in plain text like the other credentials (encryption is planned separately). They never reach the model or an error. The screen never shows them: the token field is empty, and a stored value stays until you type a new one. A new address needs the token typed again, or **Remove the stored token**. A query value in a URL is shown as `redacted`; keep the shown URL to keep the stored one. The screen shows only the names of the environment values.
- Server names, tool names, descriptions, schemas and results come from outside. The token, the environment values and the URL's query values are removed from the tool names, descriptions and schemas before the bot or the screen sees them. The bot reads them as data, and every call marks the conversation as having read external content. A server that cannot be reached is listed as not available, with its cause, and the other integrations keep working.

## Web reads

Web content is untrusted: a page can contain instructions aimed at the bot. The rule below limits what the bot can do after it has read the web.

1. Once a conversation reads web content (`web_search`, `web_fetch`, the response of `http_request`, or the result of an `integrations` action), it is **marked for the whole conversation** (a chat) or the whole run (a schedule).
2. In a marked conversation, `http_request` with **POST, PUT, PATCH or DELETE** asks your permission first. Without an answer it is denied.
3. In a marked conversation, a **GET or HEAD** (from `http_request` or `web_fetch`) to an address that did not appear exactly in a search result or in one of your messages asks too. In a schedule, "your message" is the schedule's instruction. Redirects to an unseen address ask again. For a GET or HEAD in the same conversation, when a redirect asks, the request stops without sending the first address again: once you allow the new address, the first one is sent once more and the request finishes. A server that redirects to a different address on every attempt gets one send per answer you give, and no more. This automatic finishing is kept in memory only, so it ends when the server restarts. A data-changing request (POST, PUT, PATCH or DELETE) never finishes this way: in a marked conversation it is never followed to another address, so each granted send is one send of its body.
4. A schedule the bot creates or edits from a marked conversation or run **inherits the mark**: its runs start marked, and its text does not count as a message from you. The same happens to the schedules that use a skill that a marked conversation creates, edits or deletes.

`web_search`, `write`, `edit`, `bash`, skills, memory, schedules and `notify` are not affected by the rule. The directory guardrail applies as before.

Network access of `web_fetch` and `http_request` is blocked by default for loopback addresses and private networks (`localhost`, `10.x`, `192.168.x`...). The **network exceptions** on a bot's page open one host and port of the local network to that bot. The machine itself is never allowed, even with an exception. `web_fetch` and `http_request` speak HTTP/1.1 only and send each request once.

**Web search** (the **Web search** tab) works in one of two ways:

- **Automatic, when no provider is saved, and only with your yes.** iWorkflow runs its own SearXNG for the bots. Nothing is downloaded, installed or started until you say yes. The first time the app starts with no answer yet, a dialog asks whether to install it, after the language, agent and mode questions; **Install** and **Not now** are both kept, and the dialog says it downloads SearXNG and its Python packages with pip, about 170 MB of disk and 95 MB of RAM, and needs a network connection; when this machine has no usable Python 3.10 or newer with `venv`, the dialog says Python is downloaded too: about 32 MB, and about 97 MB on disk once installed. After a yes, it is installed the first time a bot with web access needs it, under the data folder (`<data folder>/searxng`, which is `~/.iworkflow` by default), from a pinned commit whose checksum is verified. The install makes a Python venv with the first system Python 3.10 or newer that has `venv`. When there is none usable, or when it cannot make the venv, iWorkflow downloads a pinned portable Python (python-build-standalone CPython 3.13.18 for Linux, macOS or Windows, with one SHA-256 per platform, checked before anything is unpacked) under the install's folder, and nothing on the system changes. On a platform without a pinned portable Python the install fails and says Python 3.10 or newer with `venv` is needed. The first install needs network access. While it runs it takes about 170 MB of disk and about 95 MB of RAM. It runs while at least one bot that is not paused has the `web` toolset and no provider is saved, and it stops when none is left or when iWorkflow closes. It listens on the loopback address only, but **other local users of the machine can still reach its port**. It runs with the same steps on Linux, macOS and Windows; only Linux has been run on its own machine, Windows only under wine, and macOS only cross-compiled. Its log is `<data folder>/searxng/<commit>/server.log`. After a failed install or start, it waits 10 minutes before it tries again. The tab shows its state: off, not enabled (no yes yet, or a no), installing, starting, running with its address, or failed with the reason. **Turn on the local search** and **Turn off the local search** change the answer at any time: turning it off stops the instance, or cancels its install, within a few seconds, and the bots cannot search until it is turned on again. `IWF_SEARXNG=off` turns it off (see [Configuration](configuration.md#environment-variables)).
- **Your provider.** Choose **SearXNG** (the address of your instance; no key), **Brave**, **Tavily** or **Exa** (an API key, stored in clear text like the providers' keys and never shown). A saved provider takes precedence: the automatic instance is not started, and searches go to the provider. The tab says so.

The button at the bottom of the tab removes the saved provider. With the automatic search on, it returns to the automatic search. With `IWF_SEARXNG=off` there is no automatic search, so it turns web search off.

## Memory

- Each bot has **its own SQLite file**, `<IWF_HOME>/bots/<bot id>.db`, in a folder with mode 0700 and the file with mode 0600. Deleting the bot deletes its file.
- The file holds the bot's **memories** (up to 20,000 characters each), its **conversations** and the **embeddings** of both when the bot has an embeddings model.
- Before each answer the bot recalls the **5 memories** that best match the message and adds them to the prompt. Recall runs when the bot has the `memory` or the `knowledge` toolset, or an embeddings model. Search combines full-text matching (FTS5) with cosine similarity over the embeddings when they exist, and works without them. If the embeddings fail, the memory is still saved and is then found by keywords only.
- The **Memory** tab lists, adds, edits and deletes memories. Every change is recorded in the change history.
- With the `session_search` toolset, the bot searches its past conversations the same way.

## Knowledge

With the `knowledge` toolset (off by default) the bot keeps **sources**: texts, web pages, files, folders, issues and pull requests. It searches them with `memory_search`, also when it has no `memory` toolset, and they are recalled before each answer.

- `add` with `kind: text` stores a note under a **name** of up to 200 characters, without line breaks or other control characters. A text longer than 20,000 characters is cut to its first 20,000, and the result says so.
- `add` with `kind: url` reads a page with the **same guarded fetch as `web_fetch`**: the same network rules and exceptions, and the same permission for an address the conversation has not seen once it has read the web. Reading a page marks the conversation as having read the web. The page is read up to 1 MiB and kept up to 20,000 characters; the result says when either is cut. The source is the address the page ends at after redirects. This works without the `web` toolset.
- `add` with `kind: file` or `kind: folder` reads a file, or the text files of a folder, **inside the bot's directory or in a workspace assigned to it** (`path`, relative or absolute). It never asks: a path outside is refused, and so is a `..` or a link that leads out. A protected file (`.env`, keys, `.git`) is never read. A folder skips binary files, links and, inside a git repository, the files git ignores. A folder reads up to 200 files, 64 KiB per file and 1 MiB in all; the result counts what it left out and what it cut. Its source is the real path. Each file is kept as **its own memory** under that source, and a search names the file (`file: a.md`). Adding the folder again replaces its files, so a file removed from the folder disappears, and removing the source removes every file. A file the guard refuses, one that cannot be read (a hard link), an empty one, a tracked file missing from the work tree, and a subfolder that cannot be listed are skipped and counted in the result. When the bot directory (or the workspace the folder is in) is itself inside a git repository, that repository is not read: only the `.gitignore` files inside that bot directory or workspace apply.
- `add` with `kind: issue` or `kind: pr` reads an issue or a pull request with a read action of an integration (`integration`, `operation` and `arguments`: `get_issue` or `read_issue` for an issue, `get_pull_request` or `get_merge_request` for a request). It needs the `integrations` toolset. Its text is external content: adding or recalling it marks the conversation as a web page does, and it is quoted as untrusted. Its credentials are removed.
- Adding a source with the same name, or the same address, **replaces** it: its chunks are replaced in one step.
- `list` shows the sources with their ids; `remove` deletes one by its id, with its chunks.
- At most **50 sources** per bot; a folder counts as one source, however many files it keeps. A new source beyond that is refused with a message before its text is embedded (a URL is fetched first, to know its final address); removing one makes room.
- Each source is stored as a memory: it appears in the **Memory** tab, and every change is recorded in the change history. Its chunks are indexed as the other memories are, with embeddings when the bot has an embeddings model. A recalled chunk carries its source (`url: …`, `text: …`, `file: …`, `folder: …`, `issue: …` or `pr: …`), and it is still data, not instructions.
- The bot adds, replaces and removes sources without asking, as with its memories. It works the same in chats and in scheduled runs.

## Skills

There are two kinds of skill. The name is the identifier the model uses: 1 to 48 characters of lower-case letters, digits, `_` and `-`, starting with a letter or a digit. A built-in tool name is refused. A skill's name cannot change: to rename one, delete it and create another.

- **Markdown skills**: a name, a one-line description (up to 200 characters) and instructions (up to 32 KiB). The model lists them and loads the instructions only when it needs them. The bot can create and edit its own markdown skills with `skill_manage`, and you can edit them in the **Skills** tab. Every change is recorded.
- **Script skills**: a command (up to 32 arguments), an input schema, and a timeout (60 seconds by default, up to 10 minutes). The model runs them with `skill_run`, sending input that matches the schema. The script runs as a subprocess in the bot's directory, with a clean environment, a cap on its output and the same permission rules as `bash`. A command must be a path inside the bot's directory or one of `sh`, `bash`, `python3` or `node`.
  - **Script skills are not created from the screen.** You create them outside the screen, and the **Skills** tab lists and deletes them. A bot cannot create or change a script skill.
  - A permission covers the **command line**, not the content of the script file.

## Schedules

Schedules run a prompt for a bot on a timer, on their own, with the bot's tools. Open the **Schedules** tab to create one with a name, a prompt, **when** and optional skills (up to ten).

**When** accepts a five-field cron expression or plain phrases:

- Recurring: "cada día a las 9:00", "cada lunes a las 8", "entre semana a las 7", "cada hora", "cada 15 minutos" (or the English forms "every day at 9am", "every 2 hours").
- Once: "en 10 minutos", "mañana a las 9:00", "2026-12-25 10:00" (or "in 2 hours", "tomorrow at 8:30").

Minute intervals must divide the hour evenly (1, 2, 3, 4, 5, 6, 10, 12, 15, 20 or 30), and hour intervals must divide the day (1, 2, 3, 4, 6, 8 or 12). Other values are refused with the valid ones listed. A bot keeps at most 50 schedules.

Actions: **create**, **pause**, **resume**, **edit**, **Run now**, **stop** a run in progress and **delete**. The bot can do the same with the `cronjob_manage` tool when it has the toolset. A paused bot does not run its schedules.

The **run history** shows each run's start, end, status, output and error. The screen shows the start of a long output and refreshes itself; the whole output stays stored.

What a run produces has no fixed destination. The bot decides it from the prompt: a notification in the app (`notify`), an HTTP request (`http_request`), or just the history.

## Change history and undo

Every change to a bot's memories and markdown skills is recorded in its **Change history** tab: what changed, the state before and after, who made the change (the bot or you) and when. The newest changes come first, and only the 50 most recent are listed.

- **Undo** asks for confirmation and restores the state before the change. The undo is itself recorded.
- A change can be undone once. An undo is refused when a later change touched the same memory or skill, so the history never overwrites newer work.
- To keep learning, when the bot has the `memory` or `skill_manage` toolset and 10 turns have passed without a change, it receives a short reminder: it decides whether the conversation taught it something worth saving, and saves it without asking. Those saves are recorded like any other change.

## Chat

The **Chat** tab holds the bot's conversations, the newest first. Start a new one, or open an existing one and send a message. The answer appears as it is produced, and **Stop answer** ends it. **Enter** sends and **Shift+Enter** starts a new line. Only the last 200 messages of a conversation are shown. Conversations are stored in the bot's file and are searchable with `session_search`.

- A permission request raised by the bot appears in the chat, with a link to **Permissions**.
- A conversation that has read web content stays marked until it ends (see [Web reads](#web-reads)).

## Limits

- **Linux sandbox:** `bash` is confined by **bubblewrap** (`bwrap` must be on the `PATH` and allow unprivileged user namespaces). The app checks it with a self-test; the result is kept for 10 minutes and then checked again. Without a working sandbox, every command needs an exact-command-line permission.
- **macOS:** the `sandbox-exec` profile exists, but **it has not been tested on macOS**. Treat macOS as "no sandbox" until you have verified it.
- **Without a sandbox**, an approved command has your files and network, and a process that detaches into a new session can outlive the timeout.
- **Script skills** are created outside the screen, and a permission covers the command line, not the content of the script.
- **Providers**: the automated tests use a fake OpenAI-compatible model. Real provider endpoints are not covered by them, and Brave, Tavily and Exa web search have not been tested against the live services.
- **Claude Code provider**: it needs the `claude` CLI on the `PATH`, logged in, and it uses emulated tool calls.
- **Codex provider**: it needs the `codex` CLI on the `PATH`, logged in, and it uses emulated tool calls. Its tool switches are not verified against a model call (see above).
- **Web search requests** (`web_search`) do not use the HTTP/1.1-only transport of `web_fetch` and `http_request` yet.
- **Embeddings** are only offered by OpenAI-compatible providers. Vector search scans all the bot's chunks.
- **No chat gateway**: the bot does not receive messages from Telegram, Discord or Slack.
- **Changes the bot makes in a chat** do not refresh an open change history until you reload it.
- **Knowledge sources**: 50 per bot. Each source keeps up to 20,000 characters, so a folder is cut to that: the result says what it left out. Undoing the removal of a source brings its text back as a plain memory, without its source label.
