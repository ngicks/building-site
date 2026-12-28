# building-site

Building tools, builder-vm. VM defs. OCI Image

building-site holds two Go CLIs:

- `building-site` (module `builder/`) builds artifacts and manages the builder VMs. Each artifact's `config.json` declares its build. The built-in artifact `podman-static/v6.1.2` builds a static podman distribution ([podman-static]) for amd64 and arm64 inside Lima VMs.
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
just generate  # regenerates the generated files of builder/
```

Each binary embeds its module's `resource/` tree. Editing a resource requires a rebuild, or a `--resource-dir` layer at run time.

`building-site` embeds the tree as `builder/resource.tar`. `just generate` packs `builder/resource/` into that file. Run `just generate` after every edit under `builder/resource/` and commit `resource.tar` with the edit. A test fails when the two differ.

## Layout

```
justfile                 tasks for both modules
builder/                 module github.com/ngicks/building-site/builder
  cmd/building-site/       cobra wiring
  embed.go                 embeds resource.tar
  resource/                built-in builder resources
  resource.tar             generated from resource/ by `just generate`
  pkg/service/             operations behind the CLI commands
  kama.yaml                kama workflow that generates the config.json unions
  pkg/artifact/            target architectures
  pkg/build/               generic build engine and runners
  pkg/scaffold/            creates the builder VM's base disk
  pkg/buildervm/           creates, starts and stops the builder VMs
  pkg/resourcedir/         typed resource tree: layers, from inheritance, profiles, units
    configjson/            config.json model and validation
  internal/commwrap/limactl/  limactl wrapper and VM sizing
  internal/commwrap/qemuimg/  qemu-img wrapper
  pkg/tmpl/                text/template rendering
  internal/resourcetar/    packs resource/ into resource.tar
  internal/cmd/resourcetar/  command that `just generate` runs
  internal/cfg/            cache base dir
  internal/cli/            terminal prompts
handler/                 module github.com/ngicks/building-site/handler
  cmd/building-site-handler/  cobra wiring
  embed.go                    embeds resource/
  resource/kind/<name>/       built-in kind definitions
  pkg/install/                install command service
  pkg/kind/                   kind.yaml parsing and file name matching
  pkg/step/                   step engine
  pkg/extract/                safe tar.zst extraction
  pkg/resource/               layer resolution
  pkg/tmpl/                   text/template rendering
  internal/cfg/               HOME and XDG base dirs
```

The two modules are independent. Neither imports the other.

## building-site artifact

```
building-site artifact list [--resource-dir <dir>]...
building-site artifact build <name>/<variant> [--arch amd64,arm64] [--version <v>] [--recreate] [--yes] [--resource-dir <dir>]...
```

`artifact list` prints every artifact as `<name>/<variant>`. `artifact build` builds one artifact and prints the paths of the packed outputs.

An artifact is the directory `resource/artifact/<name>/<variant>/`. Both `<name>` and `<variant>` are single path elements, e.g. `podman-static/v6.1.2`. The directory is an artifact when it holds `config.json` or `from`. `list` skips any other directory, and `build` rejects its name. A file `from` makes the artifact inherit another variant, as [Inheritance](#inheritance-through-from) describes.

The resolved tree of an artifact must hold `config.json`. Its member `type` selects the kind of artifact:

- `oci-artifact`: a source checkout built by a runner and packed into an archive. The rest of this section describes it.
- `oci-image`: an artifact built as an OCI image. The model accepts it, but `artifact build` reports that it is not implemented.

An artifact carries the upstream build output unmodified. Local configuration does not belong in an artifact. The handler applies it at install time.

For each target arch, `artifact build`:

1. Prepares the runner. The `lima` runner ensures the Lima instance `building-site-<name>-<variant>-<arch>` exists and runs, e.g. `building-site-podman-static-v6.1.2-amd64`. The instance has a native guest of that arch. The arch that matches the host runs hardware-accelerated. The other arch runs under full-system emulation and is slow. The runner asks before it creates or recreates a VM unless `--yes` is given. It recreates an instance that mounts a different work dir, and `--recreate` recreates it unconditionally.
2. Checks out the source on the host with `git` into `<cache>/<name>/<variant>/work/<arch>/<source.dir>`.
3. Runs the runner's script against the checkout.
4. Assembles the built tree: it removes the `prune` paths, copies the overlay over the tree and writes the version into the version file.
5. Packs the tree into `<cache>/<name>/<variant>/out/<pack.name>` and stops the VM.

The archs build one after another. `--version` overrides `version`, and `--arch` overrides `archs`.

### config.json reference

The built-in `builder/resource/artifact/podman-static/v6.1.2/config.json`:

```json
{
  "type": "oci-artifact",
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
    "profile": "lima.yaml",
    "script": "build.sh",
    "args": ["{{ .GuestSourceDir }}", "{{ .Platform }}"]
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

`type`, `source.type` and `runner.type` select a variant of a tagged union. A `type` that names no variant is an error. Unknown members are logged as warnings and otherwise ignored. Fields marked "template" are Go text/templates with `missingkey=error`. Templates see:

- `.Name`: the artifact's `<name>`
- `.Variant`: the artifact's `<variant>`
- `.Version`: `version`, or `--version`
- `.Arch`: the target arch in GOARCH spelling, e.g. `arm64`
- `.Platform`: `linux/<arch>`
- `.GuestWorkDir`, `.GuestSourceDir`: the work dir and the checkout inside the build VM; only `runner.args` sees them

Fields:

| Field | Required | Meaning |
| --- | --- | --- |
| `type` | yes | `oci-artifact`. |
| `version` | yes | Default version to build. |
| `archs` | yes | Default target archs: `amd64`, `arm64`. `x86_64` and `aarch64` are accepted as aliases. |
| `source.type` | yes | Source kind. Only `git` is supported. |
| `source.url` | yes | Repository URL. |
| `source.ref` | yes | Template. Anything `git checkout` accepts, e.g. `tags/{{ .Version }}`. |
| `source.dir` | yes | Checkout path relative to the per-arch work dir. |
| `runner.type` | yes | Build environment. Only `lima` is supported. |
| `runner.profile` | yes for `lima` | Lima YAML relative to the artifact's resolved tree. See [Lima runner](#lima-runner). |
| `runner.script` | yes for `lima` | Bash script relative to the artifact's resolved tree. It runs in the guest as `bash -c <script> <script name> <args>...`. |
| `runner.args` | no | Templates. Arguments passed to the script. |
| `assemble.from` | yes | Template. The built tree's path relative to the checkout. |
| `assemble.prune` | no | Paths relative to the built tree to remove before the overlay is copied. |
| `assemble.overlay` | no | Directory relative to the artifact's resolved tree. Its files are copied over the built tree and overwrite existing files. |
| `assemble.versionFile` | no | Path relative to the built tree. The version and a newline are written to it. |
| `pack.format` | yes | Output format. Only `tar.zst-seekable` is supported: a tar in seekable zstd with about 1 MiB frames. |
| `pack.name` | yes | Template. Output file name under `<cache>/<name>/<variant>/out/`. |

Every path must be relative and must not contain `..`. The builder checks that `runner.profile`, `runner.script` and `assemble.overlay` exist in the resolved tree before it starts a VM.

### Lima runner

`runner.profile` is a plain Lima YAML. The runner injects the host-specific values at creation time:

- `arch`: `x86_64` or `aarch64`
- `cpus`: the host CPU count
- `memory`: the lesser of 8GiB and half the host RAM
- a writable mount of the per-arch work dir at `/mnt/building-site/work`

The runner copies the artifact's resolved tree to a temporary directory and starts the instance from a generated YAML whose `base:` points at the copied profile. The injected values win over the same keys in the profile. A setting changed in the profile takes effect only for a new instance, so use `--recreate` after editing it.

Host requirements are [Lima](https://lima-vm.io) 2.0+ (`limactl`) and `git`.

### podman-static

- The profile inherits Lima's `docker` template, which provides rootless docker with buildx. It adds a DNS fix: rootless docker cannot reach systemd-resolved's `127.0.0.53` stub, so the guest resolver uses `1.1.1.1` and `8.8.8.8`.
- `build.sh` installs `make` on demand and runs upstream's `make create-builder` and `make singlearch-tar PLATFORM=linux/<arch>`.
- The artifact holds upstream's `build/asset/podman-linux-<arch>` tree unmodified. The definition uses neither `assemble.prune` nor `assemble.overlay`. The `podman-static` kind of the handler applies the podman configuration at install time.
- The output is `podman-static-<version>-linux-<arch>.tar.zst`. Its root holds a `tag` file with the version.

### Cache layout

Built artifacts live under `${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site`. The path is the same on Linux and macOS.

```
<cache>/<name>/<variant>/
  work/<arch>/<source.dir>/   source checkout, mounted into the VM
  out/<pack.name>             packed outputs
```

### Builder resources

```
builder/resource/
  artifact/<name>/<variant>/            artifact definitions
    podman-static/v6.1.2/
      config.json
      lima.yaml
      build.sh
  machine/profile/<name>/<variant>/     machine definitions
    scaffold/default/                   VM that bootstrap turns into the base disk
      config.json
      lima.yaml
    builder/default/                    long-lived builder VM
      config.json
      Containerfile
      lima.yaml
      rootfs/
  machine/unit/<name>/<variant>/        file trees that machines share (none built in)
  automation/profile/<name>/<variant>/  automation definitions (none built in)
  automation/unit/<name>/<variant>/     ansible roles that automations share (none built in)
```

Layers resolve as described in [Resource layers](#resource-layers). A layer that adds `artifact/foo/v2/` leaves a lower layer's `artifact/foo/v1/` visible. A layer whose `artifact/foo/v1/` holds neither `config.json` nor `from` hides `foo/v1`, and `build foo/v1` reports that such a directory shadows it. A replacing layer must provide every file its resolved tree needs, or inherit them through `from`.

### Machines

A machine is the directory `machine/profile/<name>/<variant>/`. Its `config.json` declares its kind in `type`:

- `lima`: a stock cloud image that Lima boots from the machine's Lima YAML.
- `bootc`: a bootc image built from the machine's `Containerfile`. Lima boots the result from the machine's Lima YAML.

```json
{
  "type": "bootc",
  "containerfile": "Containerfile",
  "profile": "lima.yaml",
  "units": ["podman-rootful/default"]
}
```

| Field | Types | Meaning |
| --- | --- | --- |
| `type` | all | `lima` or `bootc`. Required. |
| `profile` | all | Lima YAML in the machine's resolved tree. Defaults to `lima.yaml`. |
| `units` | all | Machine units as `<name>/<variant>`, in order. |
| `containerfile` | `bootc` | Image definition in the machine's resolved tree. Defaults to `Containerfile`. |

Unknown members are logged as warnings.

#### Units and rootfs

A machine unit is the directory `machine/unit/<name>/<variant>/`. Its tree stands for `/` of a machine: `machine/unit/foo/default/etc/foo.conf` becomes `/etc/foo.conf`. A machine unit has no `config.json`. Any non-empty directory is a machine unit. It may inherit another unit through `from`. The top-level `from` file never reaches a machine.

A machine may hold a directory `rootfs/` with its own files for `/`.

The type of the machine decides how these files get there:

- `lima`: `building-site` copies them into the guest as root, once, right after it created the instance. The units come first, in the listed order, and `rootfs/` comes last. A later file replaces an earlier one at the same path. A later start copies nothing. The guest needs `bash` and GNU `tar`. The guest has booted by then, so a copied systemd unit takes effect only after a daemon-reload or a reboot.
- `bootc`: `building-site` copies nothing into the guest. The `Containerfile` copies the files into the image. Its build context is the machine's resolved tree plus each listed unit at `unit/<name>/<variant>/`, so the machine's own tree must not hold `unit` at its top level:

```dockerfile
COPY unit/podman-rootful/default/ /
COPY rootfs/ /
```

Copied files belong to root and keep the modes they have in the layer. Their modification time is 1970-01-01. For a `lima` machine, a directory that exists in the guest keeps its mode, and the copied paths get the SELinux labels of the guest's policy. Executable files and directories of the built-in layer have the mode 0755. Its other files have the mode 0644.

### Automations

An automation combines small ansible roles. The resource tree models automations, but no command runs them yet. Nothing links a machine to an automation.

An automation is the directory `automation/profile/<name>/<variant>/`. Its `config.json` lists automation units and sets their vars. `type` must be `ansible`:

```json
{
  "type": "ansible",
  "units": [
    { "unit": "hostid/default", "vars": { "hostid": "00bab10c" } },
    { "unit": "user-password/default", "vars": { "user": "root" } }
  ]
}
```

The units apply in the listed order. A unit may appear more than once.

An automation unit is the directory `automation/unit/<name>/<variant>/`. The directory is an ansible role with a `config.json` next to `tasks/main.yml`. `config.json` declares the vars of the role. `type` must be `ansible-role`:

```json
{
  "type": "ansible-role",
  "vars": [
    { "name": "user", "required": true },
    { "name": "password", "required": true, "secret": true }
  ]
}
```

| Field of a var | Meaning |
| --- | --- |
| `name` | Name of the var. Required and unique in the unit. |
| `required` | The var needs a value. |
| `secret` | The var takes its value only at run time. An automation must not set it. |

An automation is invalid when it lists a missing unit, sets a var that the unit does not declare, sets a secret var, or leaves out a required var that is not secret. Unknown members are logged as warnings.

### Inheritance through from

An artifact, a profile or a unit may hold a file named `from`. It holds one line `<name>/<variant>` of the same category, e.g. `podman-static/v6.1.2`. Surrounding whitespace is ignored. The resolved tree is the dir itself laid over the resolved tree of the definition `from` names. A file of the child hides the file at the same path of the parent. File contents never merge. The parent resolves through the layers by the same rule, so the parent may live in any layer. Chains are allowed.

A directory with `from` may omit `config.json` and inherit it. A cycle, a malformed `from` or a missing parent is an error that names the `from` file and its layer.

A variant that changes only the Lima profile of the built-in podman-static looks like this in a `--resource-dir` layer:

```
artifact/podman-static/v6.1.2-bigdisk/
  from        podman-static/v6.1.2
  lima.yaml   the changed profile
```

## building-site bootstrap

```
building-site bootstrap [--arch amd64,arm64] [--recreate] [--resource-dir <dir>]...
```

`bootstrap` creates the base disk of the builder VM for each arch and prints its path. The default arch is the host's. For each arch it:

1. Boots a temporary Lima VM from the `lima` machine `scaffold/default` and copies that machine's units and `rootfs/` into it.
2. Builds the image of the `bootc` machine `builder/default` inside that VM.
3. Installs the image over the VM's own root, restarts into it and removes the old OS.
4. Resets the identity of the system, powers the VM off and converts its disk to `<cache>/vm/builder-vm/<arch>/base.qcow2`.
5. Deletes the VM.

`base.json` next to the disk records a hash of the inputs: the resolved trees of both machines, their units and the scaffold's scripts. `bootstrap` leaves a base disk with the current hash alone unless `--recreate` is given. An edit to a definition that these inherit from also makes the base disk stale.

Host requirements are Lima 2.0+ and `qemu-img`.

## building-site builder

```
building-site builder up [--arch amd64,arm64] [--resource-dir <dir>]...
building-site builder down [--arch amd64,arm64]
```

`builder up` makes the base disk current as `bootstrap` does, then creates or starts the Lima instance `building-site-builder-<arch>` from it with the Lima YAML of `builder/default`. It deletes and recreates an instance made from an older base disk. The Lima disk `building-site-builder-<arch>-data` holds `/var/lib/containers` and survives the recreation. `builder down` stops the instances and keeps them.

`artifact build` does not use the builder VM.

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

`--resource-dir <dir>` adds a layer that holds `kind/<name>/`. The layers resolve per `kind/<name>/`, as described in [Resource layers](#resource-layers). A providing directory without `kind.yaml` hides the kind, and `install` reports that it is shadowed.

## Resource layers

Both CLIs take the repeatable `--resource-dir <dir>` flag. Each layer uses the same structure as the module's `resource/` tree. A later flag takes precedence over an earlier one, and every flag takes precedence over the built-in layer. No default location or environment variable adds layers.

Layers resolve per definition. A definition of `artifact/`, `machine/profile/`, `machine/unit/`, `automation/profile/` and `automation/unit/` is the directory `<name>/<variant>/` under the category directory. A definition of `kind/` is the directory `<name>/`.

- The highest-precedence layer that has a definition as a non-empty directory provides it wholesale. Lower layers contribute nothing to it, whether or not the providing directory holds `config.json` or `kind.yaml`. Only `from` merges files. It merges the trees of two definitions, which may come from different layers.
- An empty directory shadows nothing.
- A non-directory at a definition's path is an error. In the builder, a non-directory at `<name>` or at the category directory is an error too.
- The category directory itself shadows nothing, so a layer may add new names.
