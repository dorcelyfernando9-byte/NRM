# Nova Runtime Manager (`nrm`)

**Nova Runtime Manager (`nrm`)** es un gestor universal de runtimes, versiones por directorio, entornos aislados y tareas, escrito en **Go puro** (binario único de ~7 MB, cero dependencias externas, arranque muy rápido).

**Versión actual: 0.5.0**

## ¿Por qué elegir `nrm`?

`nrm` se centra en ser pequeño, auditable y predecible. No se incluye una tabla comparativa con otras herramientas hasta tener benchmarks reproducibles.

- **Un solo binario, cero dependencias**: compilado en Go puro (`stdlib`).
- **Sin shims**: inyecta las rutas `bin/` directamente en `PATH`, sin proceso intermedio.
- **Aislamiento real por directorio**: `go@1.22` en un servicio, `go@1.27` en otro, `node` global.
- **Conexión nativa con GitHub**: `nrm discover` + `nrm get owner/repo` con matching de OS/Arch/libc.
- **Migración sin fricción**: lee `.tool-versions`, `.nvmrc`, `.node-version`, `.python-version`, `rust-toolchain.toml` y `go.mod`.
- **Doctor mejorado**: detecta conflictos con asdf/mise/fnm/nvm/pyenv/rustup/volta, estado de PATH, token de GitHub y runtimes faltantes.
- **Descargas robustas**: reintentos con backoff + verificación SHA256.
- **Runtimes built-in**: Go, Node, Rust, Bun, Python, Zig, Deno, Java, **.NET**, **Ruby**, **PHP**, **Lua**, **Elixir** (+ plugins declarativos).

## Instalación rápida

```bash
# Desde el código fuente
go build -ldflags="-s -w" -o bin/nrm ./cmd/nrm
./bin/nrm version

# O con el script de bootstrap
curl -fsSL https://raw.githubusercontent.com/dorcelyfernando9-byte/nrm/main/install.sh | sh
```

## Comandos principales

```bash
# Diagnóstico
nrm sysinfo
nrm doctor                  # Comprueba PATH, gestores competidores, token, runtimes, lockfile…

# Descubrir e instalar desde GitHub
nrm discover zig
nrm get ziglang/zig
nrm get owner/repo@v1.2.3   # También funciona con repos privados si tienes GITHUB_TOKEN

# Versiones por directorio y globales
nrm use --dir ./servicio-a go@1.22.0
nrm use --dir ./servicio-b go@1.27.3
nrm use --global node@22.12.0
nrm use --global java@21          # Eclipse Temurin 21 (LTS)
nrm use --global java@17          # Eclipse Temurin 17 (LTS)

# Inspección y mantenimiento
nrm list
nrm which go
nrm where go
nrm uninstall go@1.22.0
nrm prune
nrm outdated
nrm upgrade

# Entorno, hooks y autocompletado
eval "$(nrm env --shell bash)"
nrm hook zsh
nrm completion bash

# Tareas con dependencias (DAG)
nrm init
nrm run build
nrm exec -- go test ./...
```

## Configuración (`nrm.toml`)

```toml
[project]
name = "mi-proyecto"

[tools]
go = "1.27.3"
node = "22.12.0"
java = "21"

[env]
NODE_ENV = "development"

[tasks]
test = "go test ./..."

[tasks.build]
cmd = "go build ./..."
depends = ["test"]
desc = "Build all packages"
```

## Plugins declarativos

Puedes añadir cualquier herramienta distribuida como archivo con una sección `[plugins.<nombre>]` en `nrm.toml`. Los plugins son **declarativos** (no ejecutan código ni se cargan dinámicamente): solo describen de dónde descargar el artefacto.

```toml
[plugins.mytool]
url = "https://example.com/mytool-{{version}}-{{os}}-{{arch}}.{{ext}}"
archive = "tar.gz"   # tar.gz | tar.xz | zip | raw
bin_dir = "bin"      # ruta relativa dentro del archivo extraído
desc = "Mi herramienta"

[tools]
mytool = "1.2.3"
```

Variables de plantilla: `{{version}}`, `{{os}}`, `{{arch}}`, `{{ext}}`. Usa `nrm plugins` para listar los integrados y los personalizados. Además, `nrm lua script.lua` y las tareas con `runtime = "lua"` permiten automatizar con scripts Lua.

## Desarrollo

```bash
go vet ./... && go test ./...   # los tests no usan red
```

CI en `.github/workflows/ci.yml`; los releases (con `.sha256` por artefacto) se generan al subir un tag `v*`. `install.sh` verifica siempre el SHA256 (`NRM_SKIP_VERIFY=1` para saltarlo).

## Variables de entorno importantes

| Variable       | Descripción                                      |
|----------------|--------------------------------------------------|
| `NRM_HOME`     | Directorio base (default `~/.nrm`)               |
| `GITHUB_TOKEN` | Token para rate limits altos y repos privados    |

## Licencia

MIT License — ver [LICENSE](LICENSE).
