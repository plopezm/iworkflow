# Relay mode

> 🇪🇸 [Versión en castellano](es/relay.md) · [← README](../README.md)

Relay mode runs a task on **another PC** while you use it as if it ran on yours. One iworkflow is the **master**: it owns the database, the interface, the repositories and the credentials. Each other PC runs **irelay**, a small headless **node** that only executes what the master asks: it creates the task's worktree, runs the agent's terminal and reports events. Nodes have no interface.

From the task's point of view nothing changes: the terminal, the file tree, the diff, the branches and the status work as they do locally. The difference is where the code runs, and that the work comes back to the master when the task finishes.

For a step-by-step walkthrough of a task's life (who does what, what travels and where it is stored), read [How relay mode works](relay-how-it-works.md).

## Setup, step by step

The master needs to know each node's address and certificate. Each node needs the master's certificate fingerprint. Do the steps in this order.

### 1. Start the master once

The master creates its certificate the first time it starts, in `relay/` inside its data folder (`~/.iworkflow/relay/` by default, or `$IWF_HOME/relay/`). It is reused on every later start, so the fingerprint a node pinned stays valid.

The master shows its fingerprint in **Settings → Integrations → Relay nodes**, in the read-only field **Master fingerprint (SHA-256)**. This is the way to get it: click the field to select it, then copy it. That is the value each node takes as `--master-fingerprint` in step 3.

It is the SHA-256 of the DER-encoded master certificate: 64 hex digits. irelay removes colons and spaces and lowercases the value before it compares, so a copy in any case, with colons or with spaces, is accepted. Anything that is not 64 hex digits after that stops the node with exit code 2.

If you cannot open the interface, the same value comes from the certificate file. This command works on Linux and macOS. Paste just the 64 hex characters it prints:

```bash
openssl x509 -in "${IWF_HOME:-$HOME/.iworkflow}/relay/relay-cert.pem" -outform DER | openssl dgst -sha256 | awk '{print $NF}'
```

`openssl dgst` puts a label before the digits (for example `SHA2-256(stdin)=`); the last field is the digits whatever the label. If you moved the data folder from the settings screen, use that folder instead of `~/.iworkflow`.

### 2. Build irelay

irelay is the `cmd/irelay` binary. The Makefile builds it:

| Target | Result |
|---|---|
| `make irelay` | `bin/irelay` (or `bin/irelay.exe` on Windows), for the machine you build on |
| `make irelay-cross` | `dist/irelay/irelay-<os>-<arch>` for `linux/amd64`, `darwin/arm64`, `darwin/amd64` and `windows/amd64` (`.exe` on Windows). Set `IRELAY_TARGETS` to choose others |

The binaries are static (`CGO_ENABLED=0`), so a node needs no toolchain. There is no install target: copy the binary to the node. The release publishes the same binary in archives named `irelay-<version>-<os>.tar.gz` or `.zip`, for Linux x86_64, Windows x86_64, macOS arm64 and macOS x86_64. Every node must be built from the same source as the master (see [Limits](#limits)).

### 3. Start the node

On each node, give irelay at least one **allowed root** (a folder it may work inside) and the master's fingerprint:

```bash
bin/irelay --root /home/ana/projects --name ana-pc --master-fingerprint <64 hex digits from step 1>
```

Most flags have an environment variable (`--version` has none), and a flag wins over its variable:

| Flag | Variable | Default | Meaning |
|---|---|---|---|
| `--root` | `IRELAY_ROOTS` (path list) | none, required | Folder the node may work inside. Repeat the flag for more. Each root is resolved to its real path |
| `--master-fingerprint` | `IRELAY_MASTER_FINGERPRINT` | none, required | The master's certificate fingerprint. The node accepts only this master |
| `--name` | `IRELAY_NAME` | the host name | Name the master shows for the node |
| `--listen` | `IRELAY_LISTEN` | `:9443` | `host:port` to listen on |
| `--data-dir` | `IRELAY_DATA_DIR` | `~/.irelay` | Folder of the node's certificate (`relay-cert.pem`, `relay-key.pem`) |
| `--max-bundle-bytes` | `IRELAY_MAX_BUNDLE_BYTES` | 2 GiB | Largest code bundle one upload may carry |
| `--git-timeout` | `IRELAY_GIT_TIMEOUT` | `2m` | Time limit of one git command |
| `--transfer-timeout` | `IRELAY_TRANSFER_TIMEOUT` | `10m` | Time limit of one git command that reads a bundle |
| `--agent-bin` | `IRELAY_AGENT_BIN` (`name=path`, comma-separated) | none | File an agent program runs, when it is not on the node's `PATH`. Repeat the flag for more; a flag replaces the variable's entry of the same name. The master names the program, never a path |

The node reports the agent programs it can run (`claude`, `pi`, `gentle-shell`): one that is on its `PATH` or has an `--agent-bin` path. The task form offers, for a chosen node, only the agents that node can run.

`irelay --version` prints the relay protocol version. A missing root or an invalid fingerprint stops the node at start with exit code 2 and a message that names the problem.

When it starts, the node prints a block like this one:

```text
 irelay "ana-pc" is starting
   Listen:      :9443
   Fingerprint: <64 hex digits>

 Paste this fingerprint in iworkflow > Settings > Relay nodes.
```

The node creates its certificate in `--data-dir` on the first start and reuses it afterwards, so the fingerprint stays the same across restarts. The certificate is renewed about 30 days before it expires (it is valid for 825 days). **A renewed certificate has a new fingerprint**, so after a renewal copy the new value into the master.

### 4. Add the node in the master

In iworkflow open **Settings → Integrations → Relay nodes** and press **Add node**. Fill in:

- **Name** (1 to 60 characters).
- **Address (host:port)**, the address the node listens on, reachable from the master.
- **Fingerprint (SHA-256)**, the 64 hex characters the node printed.

The master pins that fingerprint: it talks to the node only if the node presents that certificate. A duplicate name or address is refused. The card then shows the node's state:

| State | Meaning |
|---|---|
| Online | Reachable, with the fingerprint and version the master expects |
| Offline | Not reachable right now |
| Untrusted certificate | The node presents another certificate than the pinned one. Check the fingerprint, or whether the node was reinstalled or renewed |
| Incompatible version | The node speaks another protocol version |
| Not checked | Not probed yet |
| Revoked | Disabled. A revoked node is never used. **Restore** enables it again, **Remove** deletes it |

### 5. Run a task on the node

Create the task as usual. In the form, under **Advanced options**, the **Run on** selector lists **This PC** and each enabled node by name. The selector is shown only when an enabled node exists. You can change the node of an existing task only while it is in backlog.

Choose the node, keep the agent in **Terminal** mode, and use **Claude Code**, **pi** or **gentle-shell**: the agents that run on a node, in their terminal UI. Start the task. When a node is selected, the form shows two notices:

- *The local repository has uncommitted changes. The node only receives committed code; uncommitted changes are not sent.* This appears when the local tree is dirty.
- *The agent on the node cannot push: the node has no git credentials.*

## What travels between the master and a node

| Item | Sent to the node | Notes |
|---|---|---|
| Code | Yes, as a git bundle of the base's committed history | Sent at each start. For a base such as `origin/main`, the master first fetches that branch from origin. For a local base, the master sends its local commit, unpushed commits included. Uncommitted changes are never sent |
| Agent | The program name (`claude`), its flags and the hook name | The node runs `claude` from its own `PATH`, with its own environment |
| Task folder | The worktree's path relative to the node root, with forward slashes | No absolute paths of the master cross the wire |
| Terminal and events | Keystrokes and window size to the node; output, exit code and agent events back | Agent hooks and notifications reach the master through the node's event stream (S11) |
| Credentials | **Never** | No git credential, no token, no password, no agent login. See [Security model](#security-model) |

The node never talks to origin: its cache repositories have no remote, so it cannot fetch or push. The agent on the node cannot push for the same reason.

## Result sync

When a remote task finishes, the work comes back to the master:

1. The node commits everything pending in the task's worktree in one **WIP commit** (`git add -A`: tracked files and untracked files that git does not ignore).
2. The master fetches the task branch into its own repository, under **`refs/relay/<node>/<task>`**.
3. Only when the master holds that copy, the node removes the task's worktree and branch, and only if the branch still points at the commit the master confirmed and the worktree has no uncommitted work. A branch that moved since keeps its worktree.

A worktree with uncommitted work is refused (`worktree_dirty`) and kept. The master retries after the node has committed the pending changes again, so it clears once the work is committed. When the branch is already gone, the node removes the worktree with `git worktree remove --force`, which also deletes the worktree's **ignored files** (for example build output). That is the accepted behavior: the node keeps no copy of the ignored files.

The master keeps the copy, so diff and merge run on the master from then on. While a task still runs, its diff is read from the node.

If the node is offline when the task finishes, the task shows a **Pending sync** badge. The master retries every 30 seconds until the copy is in place, and the pending state survives a restart of the master. Work reaches the master when the task finishes. There are no periodic snapshots yet.

## Security model

- **Mutual TLS over HTTP/2.** Each side presents its own certificate. The node accepts only the master whose fingerprint it was started with. The master accepts only the node whose fingerprint was pinned when the node was added. A certificate that does not match is refused.
- **Allowed roots.** The node resolves every path it receives and works only inside its configured roots. A path that leaves them, or a symbolic link that does, is refused with `outside_roots`.
- **Protocol version check.** Both sides announce a protocol version in every request. A mismatch is refused at the handshake (HTTP 426), and the message names both versions. The current version is **3**.
- **No credentials on the wire.** Git credentials, tokens and passwords stay on the master. The master's TLS client certificate identifies the master; its private key is used only to sign the handshake and never leaves the master. The test suite checks the open requests and the frames the master sent during its round trip (bundle upload, worktree create, terminal open, input and resize, event stream) for a canary secret and for credential-like header names. It also checks the wire types for credential-like fields. Frames the master sends after that round trip are not covered.
- **Agent logins are local to each node** (S14). Configure them by hand on every node: the node runs the agent with its own environment.
- **A terminal of a node runs the node's login shell** when no program is named (the node's `$SHELL`). Any other program the master names must exist on the node's `PATH`.
- **The node keeps no master state.** Its cache repositories and task worktrees are filled by the master's transfers.

> **Security:** Anyone who can reach a node's port **and** holds the master's certificate and its private key (the files `relay-cert.pem` and `relay-key.pem` in the master's `relay/` folder) can run programs inside that node's allowed roots. The node pins the master's fingerprint and does not check anything else about who connects.
>
> - Keep each node's port on a network you trust, or behind a firewall that admits only the master's address. Do not expose it to the internet.
> - Run one master per node. A node is started with one `--master-fingerprint`, so it accepts one master.
> - Protect the master's `relay/` folder like a private key: `relay-key.pem` is the credential.
> - **Revoked** in iworkflow only stops the master from dialing that node. It changes nothing on the node, and it does not stop a client that holds the master's certificate.
> - Regenerating a node's identity (delete `relay-cert.pem` and `relay-key.pem` in its `--data-dir` and restart it) gives the node a new fingerprint, so the master shows it as **Untrusted certificate** until you copy the new value into the master. It does not stop a client that holds the master's certificate, because the node still accepts the master's fingerprint.
> - To cut off a leaked master certificate: delete `relay-cert.pem` and `relay-key.pem` in the master's `relay/` folder and start the master, which creates a new identity and shows its new fingerprint. Then restart every node with that new `--master-fingerprint`. A node started with the old fingerprint refuses the master.

## Mixed operating systems

The master and the nodes can run Linux, macOS or Windows, in any mix. The wire protocol is OS-neutral (forward slashes, no OS paths), and the node's terminals use a pseudo terminal on each system.

`make irelay-cross` compiles the node for `linux/amd64`, `darwin/arm64`, `darwin/amd64` and `windows/amd64`. **Only the build was checked.** Running a node and a task on macOS or Windows has not been exercised yet.

## Manual acceptance checklist (two machines)

Run this list on two real machines before you rely on relay mode for pi or gentle-shell. The automated tests use stand-in programs; this list uses the real `claude`, `pi` and `gentle-shell`.

**Setup.** Machine A is the master (iworkflow) and machine B is the node (irelay). Each machine has its own login for each agent; nothing is copied from A to B. On B, `claude`, `pi` and `gentle-shell` are on the `PATH` of the shell that starts irelay, or they are set with `--agent-bin`. Record the version of each (`irelay --version`, `claude --version`, `pi --version`, `gentle-shell --version`).

For each step, record pass or fail and notes.

1. **Capabilities.** Start irelay on B with the three programs. In the new-task form on A, choose B in "Run on": the agent list shows Claude Code, pi and gentle-shell. Restart irelay on B without gentle-shell (or with `--agent-bin gentle-shell=/path/that/does/not/exist`): gentle-shell leaves the list. Forcing it at the start is refused before the claim: the task stays in backlog and nothing is created on B.
2. **Claude Code.** A task on B opens its terminal, and the agent works in the task folder under B's root. A permission prompt of the agent is answered from A's terminal. File changes appear in the live diff on A.
3. **pi.** As in step 2. The run status (start and end) reaches A. Close the terminal and resume with `--continue`: the resume runs on the same node and in the same folder.
4. **gentle-shell.** As in step 2, with its dialogs shown in A's terminal.
5. **Result sync.** With A off or without network, the result of B shows as "Pendiente de sincronizar". When A is back, the copy reaches `refs/relay/<node>/<task>` and the label goes away.
6. **Refusals.** A task set to Chat, or one with cursor or agy, is refused on B. No folder is created on B.
7. **Node crash.** Kill irelay on B during a task. A shows the node offline and the terminal ends. Restart B: the task folder is still there.
8. **Credentials.** B has no copy of A's settings or logins. The logs of B do not show the password of any remote URL.

## Limits

These are the limits of relay mode in this version:

- **A new session is not offered for a node task.** A terminal task has no new session, here or on a node: the button is hidden, and a request for one is refused before the node is asked, so nothing changes on the node.
- **Remote tasks run in Terminal mode only.** A task on a node that is set to **Chat** (stream-json) is refused at the start with a message that says nodes run their agents in terminal mode. The task stays in backlog, with no worktree created on the node.
- **Only Claude Code, pi and gentle-shell run on a node, in Terminal mode.** Cursor and agy are refused on a node, and chat mode is not supported there. Any other agent is refused before the task is claimed. The task stays in backlog and nothing is created on the node. Pick one of the supported agents, or run the task on this PC.
- **A node without Claude Code is refused before the claim.** The node is asked which programs it runs before the task is claimed. A node that lacks the program refuses the start, with nothing created on it. A node that predates the capability route is trusted for Claude Code only; for any other agent the start is refused and the message asks you to update irelay on the node.
- **Agent logins and binaries are configured by hand on each node.** The master's `IWF_CLAUDE_BIN` and similar settings do not apply to a node, which uses `claude` from its own `PATH`.
- **The master's shell setting does not apply to node terminals.** A terminal of a remote task starts the node's login shell.
- **Multi-project tasks, images and related projects are refused on a node.** They are refused before the task is claimed, so the task stays in backlog and nothing is created on the node.
- **Remote tasks are read-only in the file viewer.** The file tree, the file viewer, the git changes and the content search are read through the node. Saving, staging, unstaging, discarding and committing are refused with a message: only the agent on the node changes its files.
- **Every start sends the whole history of the base.** The node's known commits are not used yet, so each bundle is complete, not incremental.
- **Only committed code travels.** Uncommitted changes in the local repository are not sent; the form warns when the tree is dirty.
- **Nodes must be rebuilt with the master.** The protocol version is checked at the handshake, so a node built from an older version is refused, and so is a master with an older one. Rebuild all of them together.
- **Certificate renewal changes the node's fingerprint.** Copy the new value into the master.

**Messages.** Refusals and status messages of relay mode are shown in English, Spanish, Chinese, German and French. A node failure that is not a specific refusal shows one generic message in the same five languages.

### Known gaps

These are open issues of this version, not design choices:

- Agent hooks and notifications have not been checked end to end with a real Claude Code or pi. pi and gentle-shell on a node are checked with a stand-in program only.
- Nothing has been run on macOS or Windows (see [Mixed operating systems](#mixed-operating-systems)).
- A worktree with more than 50,000 changed paths gets no changes list: the view shows a message instead of a partial list.
- Redaction of remote URLs in logs and errors is pattern based. It hides the userinfo of a URL (also a password with an unescaped `/`), the user and password of an scp-style remote (`user:token@host:path`), and credential-named query parameters. A credential written in another shape would not be hidden.
- The Chinese, German and French translations have not been reviewed by a native speaker.
