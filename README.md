# gopack

[![CI](https://github.com/JoshuaSkootsky/gopack-demo/actions/workflows/ci.yml/badge.svg)](https://github.com/JoshuaSkootsky/gopack-demo/actions/workflows/ci.yml)

**A fast, rootless, single-binary Dockerfile builder written in Go.**

`gopack` aims to turn a Dockerfile and a build context into a standard OCI container image — without a Docker daemon, without Docker-in-Docker, and without external helper binaries. It is a from-scratch implementation of the parts that make container builds work: Dockerfile semantics, overlay filesystem workspaces, rootless process execution, and layer/image assembly.

> **Project status: early development.**
> `gopack` is being built in the open from the ground up. Today the repository contains the Dockerfile parser (`internal/dockerfile`) and its tests. Image building, rootless execution, and the CLI are under active development — the project does not produce images yet. See the [Roadmap](#roadmap).

## Why gopack?

Container builds are one of the most common operations in software delivery, yet the default path still assumes a privileged background daemon:

- **Docker builds need a daemon.** In CI, Kubernetes, or restricted environments that means mounting a socket, running privileged containers, or setting up Docker-in-Docker — slow, heavy, and a well-known security and reliability headache.
- **Daemonless alternatives often need helpers.** Rootless modes frequently depend on extra runtime binaries (`runc`, `slirp4netns`, `fuse-overlayfs`) and a host filesystem store to keep in sync.
- **Cold builds waste work.** Copying base root filesystems, snapshotting after every instruction, and spawning processes through several layers of RPC adds up quickly.

`gopack` is an attempt to do the whole job in one Go binary: pull a base image, run build steps in rootless namespaces over an overlayfs workspace, and write out an OCI image.

## Goals

- **Daemonless and rootless** — no Docker socket, no privileged daemon, no Docker-in-Docker.
- **Single binary** — pure Go, no required external runtime or networking helpers.
- **Standard output** — OCI image layouts and Docker archives that `docker`, `podman`, and registries already understand.
- **Fast by construction** — never copy a base rootfs, commit once per stage, reuse extracted layers by digest, and cache content-addressed results.
- **Correct first** — compatibility with real Dockerfile semantics matters more than supporting a wide syntax quickly.

### Non-goals

- `gopack` is a builder, not a container runtime. It produces images; it does not supervise running containers.
- It is not a registry or a dependency proxy.
- It is not yet a security boundary for untrusted Dockerfiles (see [Security](#security)).

## How it works

```
 Dockerfile + build context
          │
          ▼
   ┌─────────────┐    FROM     ┌───────────────────────────┐
   │   parser    ├────────────►│ registry + layer cache    │
   └──────┬──────┘             │ (extract once, by digest) │
          │ stages             └─────────────┬─────────────┘
          ▼                                  │ lowerdirs
   ┌──────────────────────────────────────────────────────┐
   │ overlayfs workspace  (lowerdirs + private upperdir)  │
   │   COPY → writes to upperdir                          │
   │   RUN  → rootless init helper, sees merged rootfs    │
   └─────────────────────────┬────────────────────────────┘
                             │ commit: upperdir + whiteouts
                             ▼
              OCI image (layout / docker archive / registry)
```

1. **Parse.** The Dockerfile is parsed into stages (`FROM ... AS name`) and instructions, preserving exec/shell forms, flags, continuations, and directives.
2. **Fetch the base.** `FROM` resolves to a registry manifest (with platform selection), and each layer is extracted once into a content-addressed cache keyed by digest.
3. **Build a workspace.** Cached layer directories become overlayfs `lowerdir`s — they are never copied. A private `upperdir` collects every change made by the stage.
4. **Execute.** `COPY` writes files into the upperdir. `RUN` launches a small re-exec'd init helper that creates user and mount namespaces, `pivot_root`s into the merged rootfs, mounts `/proc` and a minimal `/dev`, applies the image's env/workdir/user, and execs the command. Metadata instructions (`CMD`, `ENV`, `WORKDIR`, ...) only update the image config.
5. **Commit.** The stage's upperdir is exported as one OCI layer; overlayfs whiteouts are translated into OCI `.wh.` entries. Base layers are passed through untouched and image history is appended.
6. **Write the image.** The result is written as an OCI image layout, a `docker save`-compatible archive, or pushed straight to a registry.

## Design principles

- **Borrow plumbing, own the core.** Registry protocol, authentication, and manifest types come from [`go-containerregistry`](https://github.com/google/go-containerregistry). Dockerfile semantics, workspaces, layer construction, and rootless execution are implemented here.
- **One commit per stage.** Filesystem changes accumulate in a single overlay upperdir and become one layer when the stage finishes — not one layer per instruction.
- **The filesystem is the source of truth.** Using overlayfs directly means the layer delta falls out of the build for free, including deletions, instead of re-scanning the whole rootfs.
- **No daemons, no helper binaries.** Rootless setup is done by the same binary re-executing itself in new namespaces.
- **Measure honestly.** Speed claims come with the Dockerfile, platform, cache state, and proof that the resulting images behave the same.

## Repository layout

| Path | Purpose | Status |
| --- | --- | --- |
| `internal/dockerfile/` | Dockerfile lexer/parser and stage syntax tree | ✅ Implemented and tested |
| `internal/build/` | Instruction semantics, stage planning, caching | Planned |
| `internal/workspace/` | Overlayfs workspaces, base-layer cache, whiteout-aware layer commit | Planned |
| `internal/exec/` | Rootless init helper: namespaces, `pivot_root`, mounts, exec | Planned |
| `internal/context/` | Build context tarring and `.dockerignore` matching | Planned |
| `internal/oci/` | Image config assembly, layer and history writing | Planned |
| `internal/registry/` | Pull/push wrapper around `go-containerregistry` | Planned |
| `cmd/gopack/` | Command-line interface | Planned |

## Roadmap

- [x] Dockerfile parser: stages, continuations, comments, parser directives, exec/shell forms, instruction flags, global `ARG`
- [ ] End-to-end `FROM` + `COPY` + `CMD`: build an image that `docker`/`podman` can run
- [ ] Build context and `.dockerignore` support
- [ ] Rootless `RUN` via the in-process init helper (user/mount namespaces, `/proc`, `/dev`, env, workdir, user)
- [ ] Config semantics: `ENV`, `ARG`, `WORKDIR`, `USER`, `ENTRYPOINT`, `EXPOSE`, `LABEL`, `SHELL`, and Docker's merge rules
- [ ] Multi-stage builds and `COPY --from`
- [ ] Content-addressed layer cache with Docker-compatible invalidation
- [ ] Outputs: OCI layout, Docker archive, registry push, base platform selection
- [ ] Benchmarks against BuildKit on real official Dockerfiles, with output equivalence checks

## Planned usage

The CLI is not implemented yet. The intended interface is:

```console
$ gopack build -t example/hello:latest .
```

Given this Dockerfile:

```dockerfile
FROM alpine:3.20
COPY hello.txt /app/hello.txt
RUN cat /app/hello.txt
CMD ["cat", "/app/hello.txt"]
```

`gopack` will pull `alpine:3.20`, apply the `COPY` and `RUN` steps in a rootless workspace, and produce an OCI image with the right config — ready to be run by Docker or Podman.

## Requirements (for building)

`gopack` targets Linux. Once the build engine lands, the expected host requirements are:

- Linux with unprivileged user namespaces enabled
- Overlayfs usable inside a user namespace (Linux 5.11+) for the zero-copy workspace
- `/etc/subuid` and `/etc/subgid` ranges for multi-ID rootless mapping
- cgroup v2 delegation for resource limits on build steps
- Network access to the registries referenced by `FROM`

macOS and Windows are not planned as build hosts initially.

## Security

`gopack` is designed to build without root by running build steps in user and mount namespaces, so a build step that compromises its container sees only mapped, unprivileged host IDs. That reduces risk, but it is **not** a hardened sandbox for hostile Dockerfiles. Resource limits, seccomp filtering, and private network namespaces for `RUN` are planned and must not be assumed today.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Prior art

`gopack` stands on the shoulders of projects that proved daemonless and rootless builds are possible: Docker's BuildKit, Buildah and Podman, and kaniko. It differs in scope: one pure-Go binary that owns the workspace, layer construction, and rootless execution, with no external runtime dependency.

## Contributing

Contributions, design feedback, and bug reports are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and expectations.

## License

Apache License 2.0. See [LICENSE](LICENSE).
