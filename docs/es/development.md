# Desarrollo

> 🇬🇧 [English version](../development.md) · [← README](../../README.es.md)

La guía de arquitectura y de código está en [ARCHITECTURE.es.md](../../ARCHITECTURE.es.md); las reglas del proyecto, en [AGENTS.md](../../AGENTS.md). Ejecuta el servidor y las comprobaciones desde la raíz del repositorio:

```bash
make tools                                     # instala templ, sqlc, goose, golangci-lint, tailwindcss y el modelo de voz si faltan
make css                                       # reconstruye solo web/static/app.css (Tailwind)
make generate                                  # templ + sqlc + tailwind (tras tocar .templ, SQL o CSS)
make dev                                       # servidor en https://127.0.0.1:3000 (reinícialo para recoger cambios)
make build                                     # binario en bin/
make server                                    # binario del servidor sin interfaz en bin/ (nunca abre el navegador)
make run                                       # arranca lo empaquetado por make dist (make prod = dist + run)
make test                                      # go test -p 2 ./... más los tests de los scripts de empaquetado
make vet                                       # go vet ./...
make lint                                      # golangci-lint run
make e2e                                       # suite completa de navegador con Playwright (o FILTER=<name>)
make e2e-smoke                                 # solo los scripts rápidos de humo de la UI
make model                                     # descarga el modelo del dictado por voz
make dist                                      # paquete de release (dist/): los binarios de escritorio y del servidor sin interfaz
make electron-build                            # empaqueta la aplicación de escritorio (dist/electron)
make fmt                                       # lista los ficheros sin formatear con gofmt
make electron-dev                              # ejecuta la ventana de Electron en desarrollo
make electron-test                             # tests unitarios del lanzador (npm test en electron/)
make bump-version VERSION=x.y.z                # fija la versión de la aplicación
```

Usa `go test -p 2 -race ./...` antes de una release para el detector de carreras, y un módulo cada vez mientras iteras (`go test -p 2 ./internal/modules/<feature>/...`).

## Grabar los GIFs de la documentación

Los GIFs del README se generan desde la aplicación real, contra una carpeta de datos desechable y los agentes falsos de la suite e2e, así que no necesitan ningún LLM y son reproducibles. Consulta [media/README.md](../media/README.md).
