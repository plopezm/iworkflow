# Production

> 🇪🇸 [Versión en castellano](es/production.md) · [← README](../README.md)

Prerequisites: Go, GNU make, `templ`, `sqlc` and the Tailwind CSS CLI (the same ones as `make generate`).

The Makefile builds and runs the app in release mode:

```bash
make dist     # 1. compile in release and package into dist/
make run      # 2. start what is already packaged
make prod     # both steps in a row (dist + run)
```

Typical flow: run `make dist` once (and again after every update), then `make run` whenever you want to start the server. `ARGS` is passed to the binary (e.g. `ARGS=--no-open`, see [Executable arguments](configuration.md#executable-arguments)). The server listens on `0.0.0.0:9000` by default, over HTTPS; change it with `SITE_ADDR`:

```bash
make run SITE_ADDR=127.0.0.1:3000 ARGS=--no-open
make dist DIST_DIR=/opt/iworkflow     # package somewhere else
```

`make dist` regenerates templ, sqlc and CSS, builds two stripped binaries, `iworkflow` (the server the desktop app
wraps) and `iworkflow-server` (the [headless server](#headless-server)), and copies the static `site/` folder into
`dist/`. All of them are required.

`make run` starts the binary with `--addr` and `--site-root` from the current directory, so the `.env` in that directory
is applied too. Make variables:

| Variable | Default |
|---|---|
| `DIST_DIR` | `dist/` at the repo root |
| `SITE_ADDR` | `0.0.0.0:9000` (all interfaces) |
| `ARGS` | none (flags for the binary) |

> **Security:** the app launches agents that run commands as your user. Its only
> protection is the access token (see [Access from other devices](configuration.md#access-from-other-devices)),
> which is demanded whenever the bind is not loopback unless you switch it off, and it travels
> over HTTPS with a self-signed certificate unless you set `IWF_TLS_CERT` and `IWF_TLS_KEY`.
> Restrict access with a firewall, a private network (Tailscale/WireGuard) or a
> reverse proxy with TLS. To limit it to the local machine:
> `make run SITE_ADDR=127.0.0.1:3000`.

## Headless server

`iworkflow-server` is the same web server without the desktop app: it never opens a browser and never shows a window.
It takes the same options as `iworkflow` (see [Executable arguments](configuration.md#executable-arguments)); `--no-open`
is accepted and changes nothing.

```bash
make server                                                  # bin/iworkflow-server, for this machine
./bin/iworkflow-server --addr 0.0.0.0:9000 --site-root web/static   # from the repository root
```

The release archives hold the packaged binary, its `site/` folder and the speech libraries:
`iworkflow-server-<version>-<os>.tar.gz` (Linux, macOS) or `.zip` (Windows). Unpack one and run
`./iworkflow-server --addr 0.0.0.0:9000` from inside its folder; `site/` is found next to the binary.

To reach it from other devices, bind an address they can route to (`0.0.0.0:9000` for every interface, or the IP of
one interface) and open the link the startup log prints (the `access token` line carries it). A non-loopback address
asks for the access token by default, so the other devices sign in with it; treat the log as sensitive. The server is
HTTPS with a self-signed certificate that the browser asks you to accept once. To limit who can connect, use a firewall
or a private network such as Tailscale (see [Access from other devices](configuration.md#access-from-other-devices)).

To deploy on another machine, copy `dist/` and start the server from inside it with
`./iworkflow-server --addr 0.0.0.0:9000`. `./iworkflow --addr 0.0.0.0:9000` also works, but it opens the browser unless
`--no-open` is given.
