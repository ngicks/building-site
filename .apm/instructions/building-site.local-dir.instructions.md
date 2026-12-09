---
description: "Where agents put their own working artifacts in building-site"
applyTo: ""
---

### Agent working artifacts go under `.local`

Put every file you produce for your own work under a `.local` directory. Do not leave such files in `/tmp`, `/var/tmp`, or tracked directories.

- Sharable artifacts go to `.local` at the bare root, next to `.bare`.
  - An artifact is sharable when another worktree can reuse it unchanged.
- Worktree-specific artifacts go to `.local` inside that worktree.
  - An artifact is worktree-specific when it derives from that worktree's source.
- Each worktree ignores `.local/` through its `.gitignore`. The bare root is not a worktree and needs no ignore entry.

### Layout

Create a directory only when you first need it. Remove a run directory when the run is over, unless the user asks to keep it.

```
<bare root>/.local
  ref/<host>/<owner>/<repo>   read-only clones of reference repositories
  cache/                      downloads reusable across worktrees, e.g. guest images
                              point XDG_CACHE_HOME here for trial runs that should share downloads

<worktree>/.local
  bin/                        binaries built from this worktree
  run/<name>/                 one directory per trial run: HOME, XDG dirs, work dirs
  log/                        logs worth keeping after a run directory is removed
```

### Exceptions

- `LIMA_HOME` needs a short path. Lima rejects an instance directory whose socket paths exceed the UNIX socket length limit, and both `.local` locations are too long. Use a short directory on a disk-backed volume such as `/var/tmp/<name>`, and delete it when the run is over.
- `/tmp` is a small tmpfs in this environment. Never put guest images or VM disks there.
