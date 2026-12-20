# Relay mode

> 🇪🇸 [Versión en castellano](es/relay.md) · [← README](../README.md)

Relay mode runs a task on **another PC** while you use it as if it ran on yours. One iworkflow is the **master**: it owns the database, the interface, the repositories and the credentials. Each other PC runs **irelay**, a small headless **node** that only executes what the master asks: it creates the task's worktree, runs the agent's terminal and reports events. Nodes have no interface.

From the task's point of view nothing changes: the terminal, the file tree, the diff, the branches and the status work as they do locally. The difference is where the code runs, and that the work comes back to the master when the task finishes.

## Setup, step by step

The master needs to know each node's address and certificate. Each node needs the master's certificate fingerprint. Do the steps in this order.

### 1. Start the master once

The master creates its certificate the first time it starts, in `relay/` inside its data folder (`~/.iworkflow/relay/` by default, or `$IWF_HOME/relay/`). It is reused on every later start, so the fingerprint a node pinned stays valid.

The master shows its fingerprint in **Settings → Integrations → Relay nodes**, in the field **Master fingerprint (SHA-256)**. Click the field to select it, then copy it. That is the value each node takes as `--master-fingerprint` in step 3.

It is the SHA-256 of the DER-encoded master certificate. irelay accepts it with any case, colons or spaces.

If you cannot open the interface, the same value comes from the certificate file. On Linux or macOS, this command prints it:

```bash
openssl x509 -in "${IWF_HOME:-$HOME/.iworkflow}/relay/relay-cert.pem" -outform der | sha256sum
```

### 2. Build irelay

irelay is the `cmd/irelay` binary. The Makefile builds it:

| Target | Result |
|---|---|
| `make irelay` | `bin/irelay` (or `bin/irelay.exe` on Windows), for the machine you build on |
| `make irelay-cross` | `dist/irelay/irelay-<os>-<arch>` for `linux/amd64`, `darwin/arm64` and `windows/amd64` (`.exe` on Windows). Set `IRELAY_TARGETS` to choose others |

The binaries are static (`CGO_ENABLED=0`), so a node needs no toolchain. There is no install target: copy the binary to the node. Every node must be built from the same source as the master (see [Limits](#limits)).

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

Choose the node, keep the agent in **Terminal** mode, and use **Claude Code**, the only agent that runs on a node. Start the task. When a node is selected, the form shows two notices:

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
3. Only when the master holds that copy, the node removes the task's worktree and branch, and only if the branch still points at the commit the master confirmed. A branch that moved since keeps its worktree.

The master keeps the copy, so diff and merge run on the master from then on. While a task still runs, its diff is read from the node.

If the node is offline when the task finishes, the task shows a **Pending sync** badge. The master retries every 30 seconds until the copy is in place, and the pending state survives a restart of the master. Work reaches the master when the task finishes. There are no periodic snapshots yet.

## Security model

- **Mutual TLS over HTTP/2.** Each side presents its own certificate. The node accepts only the master whose fingerprint it was started with. The master accepts only the node whose fingerprint was pinned when the node was added. A certificate that does not match is refused.
- **Allowed roots.** The node resolves every path it receives and works only inside its configured roots. A path that leaves them, or a symbolic link that does, is refused with `outside_roots`.
- **Protocol version check.** Both sides announce a protocol version in every request. A mismatch is refused at the handshake (HTTP 426), and the message names both versions. The current version is **3**.
- **No credentials on the wire.** Git credentials, tokens and passwords stay on the master. The master's TLS client certificate identifies the master; its private key is used only to sign the handshake and never leaves the master. The test suite checks that the requests the master sends contain no canary secret, and no credential-like field exists in the wire types.
- **Agent logins are local to each node** (S14). Configure them by hand on every node: the node runs the agent with its own environment.
- **A terminal of a node runs the node's login shell** when no program is named (the node's `$SHELL`). Any other program the master names must exist on the node's `PATH`.
- **The node keeps no master state.** Its cache repositories and task worktrees are filled by the master's transfers.

Anyone who can reach a node's port and holds a certificate the node pinned can run programs in its roots. Pin only the master, and keep the node's port on a network you trust.

## Mixed operating systems

The master and the nodes can run Linux, macOS or Windows, in any mix. The wire protocol is OS-neutral (forward slashes, no OS paths), and the node's terminals use a pseudo terminal on each system.

`make irelay-cross` compiles the node for `linux/amd64`, `darwin/arm64` and `windows/amd64`. **Only the build was checked.** Running a node and a task on macOS or Windows has not been exercised yet.

## Limits

These are the limits of relay mode in this version:

- **Remote tasks run in Terminal mode only.** A task on a node that is set to **Chat** (stream-json) is refused at the start with a message that says nodes run their agents in terminal mode. The task stays in backlog, with no worktree created on the node.
- **Only Claude Code runs on a node.** Other agents (`pi`, `gentle-shell`, `cursor`, `agy`) are refused when the agent starts, which is after the node's worktree is created. The task ends in **failed** with that message, and its worktree stays on the node. Pick Claude Code, or run the task on this PC.
- **Agent logins and binaries are configured by hand on each node.** The master's `IWF_CLAUDE_BIN` and similar settings do not apply to a node, which uses `claude` from its own `PATH`.
- **The master's shell setting does not apply to node terminals.** A terminal of a remote task starts the node's login shell.
- **Multi-project tasks and images are refused on a node.** Both are refused at the start, with the task left in backlog.
- **Related projects are not sent to a node.** A remote task starts without the related projects: its agent does not see their folders. Unlike multi-project tasks, this is not refused.
- **The file viewer and file writes of a remote task are not routed to the node.** The file tree is listed from the node; opening and saving a file uses this PC's copy.
- **Every start sends the whole history of the base.** The node's known commits are not used yet, so each bundle is complete, not incremental.
- **Only committed code travels.** Uncommitted changes in the local repository are not sent; the form warns when the tree is dirty.
- **Nodes must be rebuilt with the master.** The protocol version is checked at the handshake, so a node built from an older version is refused, and so is a master with an older one. Rebuild all of them together.
- **Certificate renewal changes the node's fingerprint.** Copy the new value into the master.

### Known gaps

These are open issues of this version, not design choices:

- A node that is disabled or removed blocks diff and merge of a task that is already synced, because the node is looked up first.
- If removing the node's branch fails after a merge, nothing retries it.
- Discarding a remote task that never synced leaves its worktree on the node.
- Agent hooks and notifications are wired through the node's event stream, but they have not been checked end to end with a real Claude Code.
- Nothing has been run on macOS or Windows (see [Mixed operating systems](#mixed-operating-systems)).
