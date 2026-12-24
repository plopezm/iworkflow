# Producción

> 🇬🇧 [English version](../production.md) · [← README](../../README.es.md)

Requisitos previos: Go, GNU make, `templ`, `sqlc` y la CLI de Tailwind CSS (los mismos que `make generate`).

El Makefile compila y ejecuta la aplicación en modo release:

```bash
make dist     # 1. compila en release y empaqueta en dist/
make run      # 2. arranca lo que ya está empaquetado
make prod     # ambos pasos seguidos (dist + run)
```

Flujo habitual: ejecuta `make dist` una vez (y de nuevo tras cada actualización) y `make run` cada vez que quieras arrancar el servidor. `ARGS` se pasa al binario (p. ej. `ARGS=--no-open`; ver [Argumentos del ejecutable](configuration.md#argumentos-del-ejecutable)). Por defecto, el servidor escucha en `0.0.0.0:9000`, por HTTPS; cámbialo con `SITE_ADDR`:

```bash
make run SITE_ADDR=127.0.0.1:3000 ARGS=--no-open
make dist DIST_DIR=/opt/iworkflow     # empaquetar en otra ruta
```

`make dist` regenera templ, sqlc y CSS, compila dos binarios sin símbolos, `iworkflow` (el servidor que envuelve la
aplicación de escritorio) e `iworkflow-server` (el [servidor sin interfaz](#servidor-sin-interfaz)), y copia la carpeta
estática `site/` en `dist/`. Todos son necesarios.

`make run` arranca el binario con `--addr` y `--site-root` desde el directorio actual, así que el `.env` de ese directorio
también se aplica. Variables de make:

| Variable | Por defecto |
|---|---|
| `DIST_DIR` | `dist/` en la raíz del repositorio |
| `SITE_ADDR` | `0.0.0.0:9000` (todas las interfaces) |
| `ARGS` | ninguno (flags del binario) |

> **Seguridad:** la aplicación lanza agentes que ejecutan comandos con tu usuario. Su única
> protección es el token de acceso (ver [Acceso desde otros dispositivos](configuration.md#acceso-desde-otros-dispositivos)),
> que se exige siempre que el bind no sea loopback, salvo que lo desactives, y viaja por HTTPS con un certificado autofirmado (salvo que definas `IWF_TLS_CERT` e `IWF_TLS_KEY`).
> Restringe el acceso con un firewall, una red privada (Tailscale/WireGuard) o un
> reverse proxy con TLS. Para limitarlo a la máquina local:
> `make run SITE_ADDR=127.0.0.1:3000`.

## Servidor sin interfaz

`iworkflow-server` es el mismo servidor web sin la aplicación de escritorio: nunca abre un navegador y nunca muestra
una ventana. Acepta las mismas opciones que `iworkflow` (ver [Argumentos del ejecutable](configuration.md#argumentos-del-ejecutable));
`--no-open` se acepta y no cambia nada.

```bash
make server                                                  # bin/iworkflow-server, para esta máquina
./bin/iworkflow-server --addr 0.0.0.0:9000 --site-root web/static   # desde la raíz del repositorio
```

Los archivos de release contienen el binario empaquetado, su carpeta `site/` y las librerías de voz:
`iworkflow-server-<versión>-<os>.tar.gz` (Linux, macOS) o `.zip` (Windows). Descomprime uno y ejecuta
`./iworkflow-server --addr 0.0.0.0:9000` desde dentro de su carpeta; `site/` se busca junto al binario.

Para llegar desde otros dispositivos, fija una dirección a la que puedan llegar (`0.0.0.0:9000` para todas las
interfaces, o la IP de una interfaz) y abre el enlace que imprime el log al arrancar (la línea `access token` lo lleva).
Una dirección que no es loopback exige el token de acceso por defecto, así que los demás dispositivos entran con él; trata
el log como sensible. El servidor es HTTPS con un certificado autofirmado que el navegador pide aceptar una vez. Para
limitar quién puede conectarse, usa un firewall o una red privada como Tailscale (ver [Acceso desde otros dispositivos](configuration.md#acceso-desde-otros-dispositivos)).

Para desplegarlo en otra máquina, copia `dist/` y arranca el servidor desde dentro con
`./iworkflow-server --addr 0.0.0.0:9000`. `./iworkflow --addr 0.0.0.0:9000` también funciona, pero abre el navegador salvo
que se use `--no-open`.
