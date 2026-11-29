# Nova Runtime Manager (`nrm`)

**Nova Runtime Manager (`nrm`)** es un gestor universal de runtimes, versiones por directorio, entornos aislados y tareas, escrito en **Go puro** (binario único de ~7 MB, cero dependencias externas, 4 ms de arranque).

## ¿Por qué elegir `nrm` frente a `asdf`, `mise`, `proto`, `fnm`, `volta`, `uv` o `rustup`?

- **Un solo binario, cero dependencias**: compilado en Go puro (`stdlib`), sin cientos de crates ni plugins en Bash.
- **0 ms de overhead por shims**: inyecta las rutas `bin/` directamente en `PATH` y limpia versiones de otros proyectos al cambiar de carpeta.
- **Aislamiento real por directorio**: usa `go@1.22.0` en `./servicio-a`, `go@1.27.3` en `./servicio-b` y `node@22.12.0` de forma global en `~/.nrm/nrm.toml`.
- **Conexión nativa con GitHub**: descubre lenguajes por topic (`nrm discover --topic programming-language`) e instala releases compatibles automáticamente según tu OS, arquitectura y `libc` (`nrm get owner/repo`).
- **Migración sin fricción**: lee automáticamente `.tool-versions` (`asdf`/`mise`), `.nvmrc`/`.node-version` (`fnm`), `.python-version` (`uv`/`pyenv`), `rust-toolchain.toml` (`rustup`) y `go.mod`.

## Compilación e instalación

```bash
cd /workspaces/name/nrm
go build -ldflags="-s -w" -o bin/nrm ./cmd/nrm
```

## Comandos principales

```bash
# Verificar sistema operativo, arquitectura y libc
nrm sysinfo
nrm doctor

# Descubrir lenguajes en GitHub (topic:programming-language)
nrm discover zig
nrm get ziglang/zig

# Versiones aisladas por directorio y globales
nrm use --dir ./servicio-a go@1.22.0
nrm use --dir ./servicio-b go@1.27.3
nrm use --global node@22.12.0

# Inspección y mantenimiento
nrm list
nrm which go
nrm where go
nrm uninstall go@1.22.0
nrm prune

# Entorno directo, hooks y autocompletado
eval "$(nrm env --shell bash)"
nrm hook zsh
nrm completion bash

# Tareas con DAG de dependencias
nrm init
nrm run build
```
