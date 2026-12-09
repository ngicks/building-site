---
description: "building-site repository layout, resource override rules, and artifact cache convention"
applyTo: ""
---

### Repository layout

```
justfile                  delegates build/test/lint/vet/fmt to both modules
builder/                  Go module github.com/ngicks/building-site/builder
  embed.go                embeds the resource dir
  cmd/building-site       the builder CLI
  resource
    artifact/<name>       one artifact definition per leaf dir with config.json
    builder               builder VM definitions
    machine               one directory per machine definition
    automation            ansible steps
handler/                  Go module github.com/ngicks/building-site/handler
  embed.go                embeds the resource dir
  cmd/building-site-handler  the handler CLI
  resource
    kind/<name>/kind.yaml one definition per artifact kind
    kind/<name>/overlay   configuration the kind lays over the installed tree
```

- `builder` and `handler` are independent modules. Do not add `replace` directives, a `go.work`, or cross-module imports.
- Use the root `justfile` for tasks that span both modules. Do not add a Makefile.
- Put a wrapper around an external command in `internal/commwrap/<command>`, e.g. `internal/commwrap/limactl`. A future `oci-distproxy` wrapper goes there too.
- Resolve directories and other process-wide settings in `internal/cfg` of each module. Do not add a separate package per directory kind.

### Resource layers

- The embedded `resource` dir of each module is the built-in layer.
- Users add layers at runtime with the repeatable `--resource-dir` flag. Each layer uses the same directory structure as the module's `resource` dir.
- A later `--resource-dir` takes precedence over an earlier one. Every `--resource-dir` takes precedence over the built-in layer.
- Layers resolve per unit and never merge files. Do not add merge or extension semantics.
  - The unit of `artifact`, `machine` and `kind` is the first path component under the category dir. The unit of `builder` is the whole `builder` dir.
  - The highest-precedence layer that has a unit as a non-empty dir provides that unit wholesale. A marker file is not required: a non-empty `artifact/foo` without `config.json` still hides every lower `artifact/foo` tree, including nested artifacts.
  - An empty dir shadows nothing.
  - A non-directory at a unit's path is an error.
  - The category dir itself shadows nothing. A layer may add new names.
  - Asking for a name that a dir without `config.json` or `kind.yaml` shadows is an error that names the shadowing layer.

### Artifact cache

- Save built artifacts under `${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site/<artifact name>/`.
- Resolve that path literally. `os.UserCacheDir` returns a different location on macOS.
- Work dirs: `<artifact name>/work/<arch>/`
- Packed outputs: `<artifact name>/out/<pack.name>`, e.g. `podman-static/out/podman-static-<version>-linux-<arch>.tar.zst`

### Artifacts

- An artifact carries upstream's build output unmodified, plus an optional version stamp file. Do not bundle our own configuration into an artifact at build time. The handler applies it at install time.
- Each leaf dir under `builder/resource/artifact` must have `config.json`. It declares the artifact's build, including the runner.
  - Only the `lima` runner exists today.
  - Discovery does not descend into a dir that holds `config.json`, so a dir inside an artifact is never an artifact.
- Build behaviour belongs in `config.json`. Do not add artifact-specific Go. Add a generic capability to the build engine when an artifact needs one.
- The artifact name is the slash path relative to `resource/artifact`. The Lima instance name is `building-site-<name with / replaced by ->-<arch>`.
- podman-static:
  - Use one Lima VM per target arch, each with a native guest of that arch. Do not cross-build inside one VM with qemu binfmt.
    - The calling host may be arm64. The guest matching the host arch runs hardware-accelerated, and only the other guest runs emulated.
  - The VM profile inherits Lima's `docker` template.
  - The definition uses no `assemble.prune` or `assemble.overlay`. The engine keeps both for other artifacts.

### Bootstrap

- `bootstrap` is reserved for bringing up the bootc-managed builder VM. Its definitions live in `builder/resource/builder`.
- Artifact builds are expected to move from Lima into that VM later.
- It is not implemented. The CLI has no `bootstrap` command.

### Artifact handling

- An artifact's only metadata is its kind. The metadata lives outside the tar.
- The handler takes the kind only from `--kind` today. Later it takes the kind from the OCI `artifactType`.
- `handler/resource/kind/<name>/kind.yaml` declares how a kind is handled, with text/template expressions. Do not hard-code kind-specific handling in Go. Add a generic step type when a kind needs a new operation.
- The handler applies our configuration at install time.
  - The `remove` step masks upstream files.
  - The `overlay` step copies a dir of the kind dir over the installed tree. It renders `.tmpl` files as templates and copies other files verbatim.
  - State install paths directly in `.tmpl` files. Do not patch them afterwards with `replace`.
- The podman-static configuration lives in `handler/resource/kind/podman-static/overlay`. It originated from `podman-static-dist/rc/resource` in github.com/ngicks/dotfiles-tool. This repository now maintains it as templates.
  - `etc/containers/__additional_podman-in-podman` holds fixed `/root` paths for a container mount. Keep it verbatim, not templated.
- Installs go to `${XDG_DATA_HOME:-$HOME/.local/share}/ngicks/building-site/<kind>/<version>`, with a `current` symlink next to the version dirs.
- The target for artifact output is an OCI image or OCI artifact, loaded into local containers-storage or pushed to a registry. The tar.zst in the cache dir is the interim output.
- OCI transport is not implemented.
  - When it is added, the tools shell out to `oci-distproxy` for push and pull. Do not link a registry client into them.
  - The `oci-distproxy` CLI is not final. Check its current interface before coding against it.
