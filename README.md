# building-site

Building tools, builder-vm. VM defs. OCI Image

building-site holds two Go CLIs:

- `building-site` (module `builder/`) builds artifacts. Each artifact's `config.json` declares its build. The built-in artifact `podman-static` builds a static podman distribution ([podman-static]) for amd64 and arm64 inside Lima VMs.
- `building-site-handler` (module `handler/`) installs built artifacts. Kind definition files declare what an install does.

Artifact output targets an OCI image or OCI artifact. The builder will load it directly into local containers-storage or push it to a registry through `oci-distproxy`. Neither is implemented yet. The interim output is a tar.zst in the cache dir.

[podman-static]: https://github.com/mgoltzsche/podman-static

## Build

The root `justfile` runs each task in both modules:

```sh
just build   # builds both CLIs into .local/bin/
just test
just lint
just vet
just fmt
just check   # fmt, lint, vet, build, test
```

Each binary embeds its module's `resource/` tree. Editing a resource requires a rebuild, or a `--resource-dir` layer at run time.

## Layout

```
justfile                 tasks for both modules
builder/                 module github.com/ngicks/building-site/builder
  cmd/building-site/       cobra wiring
  embed.go                 embeds resource/
  resource/                built-in builder resources
  internal/service/        operations behind the CLI commands
  internal/artifact/       config.json parsing and validation
  internal/build/          generic build engine and runners
  internal/resource/       layer resolution
  internal/commwrap/limactl/  limactl wrapper and VM sizing
  internal/tmpl/           text/template rendering
  internal/cfg/            cache base dir
  internal/cli/            terminal prompts
handler/                 module github.com/ngicks/building-site/handler
  cmd/building-site-handler/  cobra wiring
  embed.go                    embeds resource/
  resource/kind/<name>/       built-in kind definitions
  internal/install/           install command service
  internal/kind/              kind.yaml parsing and file name matching
  internal/step/              step engine
  internal/extract/           safe tar.zst extraction
  internal/resource/          layer resolution
  internal/tmpl/              text/template rendering
  internal/cfg/               HOME and XDG base dirs
```

The two modules are independent. Neither imports the other.

## building-site artifact

```
building-site artifact list [--resource-dir <dir>]...
building-site artifact build <name> [--arch amd64,arm64] [--version <v>] [--recreate] [--yes] [--resource-dir <dir>]...
```

`artifact list` prints the resolved artifact names. `artifact build` builds one artifact and prints the paths of the packed outputs.

An artifact is a directory under `resource/artifact/` that directly contains `config.json`. Its name is its slash path relative to `resource/artifact/`, so artifacts may nest, e.g. `tools/foo`. Discovery stops at a directory that holds `config.json`, so a directory inside an artifact, such as its overlay, is never an artifact. A directory tree without `config.json` is not an artifact: `list` skips it, and `build` rejects its name.

An artifact carries the upstream build output unmodified. Local configuration does not belong in an artifact. The handler applies it at install time.

For each target arch, `artifact build`:

1. Prepares the runner. The `lima` runner ensures the Lima instance `building-site-<name>-<arch>` exists and runs, where `<name>` has every `/` replaced by `-`. The instance has a native guest of that arch. The arch that matches the host runs hardware-accelerated. The other arch runs under full-system emulation and is slow. The runner asks before it creates or recreates a VM unless `--yes` is given. It recreates an instance that mounts a different work dir, and `--recreate` recreates it unconditionally.
2. Checks out the source on the host with `git` into `<cache>/<name>/work/<arch>/<source.dir>`.
3. Runs the runner's script against the checkout.
4. Assembles the built tree: it removes the `prune` paths, copies the overlay over the tree and writes the version into the version file.
5. Packs the tree into `<cache>/<name>/out/<pack.name>` and stops the VM.

The archs build one after another. `--version` overrides `version`, and `--arch` overrides `archs`.

### config.json reference

The built-in `builder/resource/artifact/podman-static/config.json`:

```json
{
  "version": "v6.1.2",
  "archs": ["amd64", "arm64"],
  "source": {
    "type": "git",
    "url": "https://github.com/mgoltzsche/podman-static",
    "ref": "tags/{{ .Version }}",
    "dir": "podman-static"
  },
  "runner": {
    "type": "lima",
    "lima": {
      "profile": "lima.yaml",
      "script": "build.sh",
      "args": ["{{ .GuestSourceDir }}", "{{ .Platform }}"]
    }
  },
  "assemble": {
    "from": "build/asset/podman-linux-{{ .Arch }}",
    "versionFile": "tag"
  },
  "pack": {
    "format": "tar.zst-seekable",
    "name": "podman-static-{{ .Version }}-linux-{{ .Arch }}.tar.zst"
  }
}
```

Unknown members are errors. Fields marked "template" are Go text/templates with `missingkey=error`. Templates see:

- `.Name`: the artifact name
- `.Version`: `version`, or `--version`
- `.Arch`: the target arch in GOARCH spelling, e.g. `arm64`
- `.Platform`: `linux/<arch>`
- `.GuestWorkDir`, `.GuestSourceDir`: the work dir and the checkout inside the build VM; only `runner.lima.args` sees them

Fields:

| Field | Required | Meaning |
| --- | --- | --- |
| `version` | yes | Default version to build. |
| `archs` | yes | Default target archs: `amd64`, `arm64`. `x86_64` and `aarch64` are accepted as aliases. |
| `source.type` | yes | Source kind. Only `git` is supported. |
| `source.url` | yes | Repository URL. |
| `source.ref` | yes | Template. Anything `git checkout` accepts, e.g. `tags/{{ .Version }}`. |
| `source.dir` | yes | Checkout path relative to the per-arch work dir. |
| `runner.type` | yes | Build environment. Only `lima` is supported. |
| `runner.lima.profile` | yes for `lima` | Lima YAML relative to the artifact dir. See [Lima runner](#lima-runner). |
| `runner.lima.script` | yes for `lima` | Bash script relative to the artifact dir. It runs in the guest as `bash -c <script> <script name> <args>...`. |
| `runner.lima.args` | no | Templates. Arguments passed to the script. |
| `assemble.from` | yes | Template. The built tree's path relative to the checkout. |
| `assemble.prune` | no | Paths relative to the built tree to remove before the overlay is copied. |
| `assemble.overlay` | no | Directory relative to the artifact dir. Its files are copied over the built tree and overwrite existing files. |
| `assemble.versionFile` | no | Path relative to the built tree. The version and a newline are written to it. |
| `pack.format` | yes | Output format. Only `tar.zst-seekable` is supported: a tar in seekable zstd with about 1 MiB frames. |
| `pack.name` | yes | Template. Output file name under `<cache>/<name>/out/`. |

Every path must be relative and must not contain `..`. The builder checks that `runner.lima.profile`, `runner.lima.script` and `assemble.overlay` exist before it starts a VM.

### Lima runner

`runner.lima.profile` is a plain Lima YAML. The runner injects the host-specific values at creation time:

- `arch`: `x86_64` or `aarch64`
- `cpus`: the host CPU count
- `memory`: the lesser of 8GiB and half the host RAM
- a writable mount of the per-arch work dir at `/mnt/building-site/work`

The runner copies the artifact dir to a temporary directory and starts the instance from a generated YAML whose `base:` points at the copied profile. The injected values win over the same keys in the profile. A setting changed in the profile takes effect only for a new instance, so use `--recreate` after editing it.

Host requirements are [Lima](https://lima-vm.io) 2.0+ (`limactl`) and `git`.

### podman-static

- The profile inherits Lima's `docker` template, which provides rootless docker with buildx. It adds a DNS fix: rootless docker cannot reach systemd-resolved's `127.0.0.53` stub, so the guest resolver uses `1.1.1.1` and `8.8.8.8`.
- `build.sh` installs `make` on demand and runs upstream's `make create-builder` and `make singlearch-tar PLATFORM=linux/<arch>`.
- The artifact holds upstream's `build/asset/podman-linux-<arch>` tree unmodified. The definition uses neither `assemble.prune` nor `assemble.overlay`. The `podman-static` kind of the handler applies the podman configuration at install time.
- The output is `podman-static-<version>-linux-<arch>.tar.zst`. Its root holds a `tag` file with the version.

### Cache layout

Built artifacts live under `${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site`. The path is the same on Linux and macOS.

```
<cache>/<name>/
  work/<arch>/<source.dir>/   source checkout, mounted into the VM
  out/<pack.name>             packed outputs
```

### Builder resources

```
builder/resource/
  artifact/<name>/          artifact definitions, each with config.json
    podman-static/
      config.json
      lima.yaml
      build.sh
  builder/                  builder VM definitions (empty)
  machine/<name>/           machine definitions (empty)
  automation/               automation steps (empty)
```

Layers resolve as described in [Resource layers](#resource-layers). The units are:

- `artifact/<first>/`, where `<first>` is the first path component of an artifact name. The providing layer decides alone which artifacts exist below `artifact/<first>/`. A layer that adds `artifact/foo/bar/config.json` hides every lower-layer artifact under `artifact/foo/`, including `foo` itself. A layer whose `artifact/foo/` holds only a README hides `foo`, and `build foo` reports that a directory without `config.json` shadows it. A replacing layer must provide every file its `config.json` references.
- `builder/` as a whole.
- `machine/<name>/`.

### bootstrap

`bootstrap` is reserved for bringing up the bootc-managed builder VM, whose definitions will live in `resource/builder/`. It is not implemented, and the CLI has no `bootstrap` command.

## building-site-handler install

```
building-site-handler install --kind <kind> <file> [--resource-dir <dir>]...
building-site-handler kinds
```

An artifact's only metadata is its kind, such as `podman-static`. The metadata lives outside the tarball. The handler takes the kind from `--kind`. A future OCI transport will take it from the OCI `artifactType`. The file name must match the kind's `source.name`, whose named groups supply the version and arch.

`install` prints the installed tree's path. `kinds` prints the resolved kind names.

The built-in `podman-static` kind installs into `${XDG_DATA_HOME:-$HOME/.local/share}/ngicks/building-site/podman-static/<version>` and points the `current` symlink there. It does not link anything into `$HOME` and does not touch systemd. Its steps:

1. `extract` unpacks the artifact.
2. `remove` deletes upstream's `etc/containers/storage.conf.d` and `etc/containers/containers.conf.d`. Podman 6 lets these drop-ins override the main config files. Upstream's `storage.conf.d/00-podman-static.conf` hardcodes `/usr/local/bin/fuse-overlayfs`, which would shadow the dist-relative `mount_program` of the overlaid `storage.conf`.
3. `overlay` copies `kind/podman-static/overlay/` over the tree. Its `.tmpl` files render the install paths from `.Home`, `.DataHome` and `.DataDir`. Tokens that expand at session time, such as `$XDG_RUNTIME_DIR` and `${PATH}`, stay literal. `etc/containers/__additional_podman-in-podman/` is copied verbatim.
4. `replace` makes the `/usr/local/bin/podman` command in the systemd user units absolute.
5. `symlink` points `current` at the new version.

The overlay originates from `podman-static-dist/rc/resource` in github.com/ngicks/dotfiles-tool. This repository maintains it as templates.

### Kind definitions

`handler/resource/kind/<name>/kind.yaml` declares a kind. The built-in `podman-static/kind.yaml` documents the schema in its comments. A definition has:

- `artifactType`: the OCI artifactType, kept for the future OCI transport.
- `source.name`: a regexp over the file name. Its named groups, such as `Version` and `Arch`, become template data.
- `steps`: steps run in order:
  - `extract`: unpacks the tar.zst to `to`.
  - `remove`: deletes every tree entry that a `glob` pattern matches, directories recursively. A pattern that matches nothing is not an error.
  - `overlay`: copies the directory `from`, relative to the kind directory, over the tree. It creates directories, overwrites files and replaces a symlink instead of writing through it. A file whose name ends in `.tmpl` is rendered as a template and written without the suffix. Other files are copied verbatim. A rendered name that collides with another entry is an error.
  - `replace`: substitutes literal strings in the files that a `glob` pattern matches, optionally only on lines that match `lines`.
  - `symlink`: points `path` at `target`.

Every path and substitution value is a Go text/template with `missingkey=error`, except `remove.glob` and `overlay.from`. Templates, including `.tmpl` overlay files, see `.Kind`, `.HostArch`, `.Home`, `.DataHome`, `.CacheDir`, `.DataDir`, the `source.name` groups and, after the extract step, `.Dest`. The `env` function reads an environment variable.

The handler extracts into a staging directory next to the destination and moves it into place before the first symlink step. A failed install leaves the previous tree and link untouched. Reinstalling a version replaces its tree.

`--resource-dir <dir>` adds a layer that holds `kind/<name>/`. The unit is `kind/<name>/`, resolved as described in [Resource layers](#resource-layers). A providing directory without `kind.yaml` hides the kind, and `install` reports that it is shadowed.

## Resource layers

Both CLIs take the repeatable `--resource-dir <dir>` flag. Each layer uses the same structure as the module's `resource/` tree. A later flag takes precedence over an earlier one, and every flag takes precedence over the built-in layer. No default location or environment variable adds layers.

Layers resolve per unit and never merge files. The unit of `artifact/`, `machine/` and `kind/` is the first path component under the category directory. The unit of `builder/` is the whole directory.

- The highest-precedence layer that has a unit as a non-empty directory provides that unit wholesale. Lower layers contribute nothing to it, whether or not the providing directory holds `config.json` or `kind.yaml`.
- An empty directory shadows nothing.
- A non-directory at a unit's path is an error.
- The category directory itself shadows nothing, so a layer may add new names.
