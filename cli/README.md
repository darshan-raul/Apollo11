# `apollo` — Apollo 11 Glass-Box Lab CLI

`apollo` automates host verification, `Apollo11` workspace setup, multi-node `kind` cluster management, clean stage transitions, and verification while **echoing every underlying command** (`kind`, `kubectl`, `helm`, `bash`) so nothing happens behind a black box.

## Build & Install

```bash
cd cli
make install   # installs ~/.local/bin/apollo
```

Or run directly:

```bash
make build
./bin/apollo --help
```

## Quick Start

```bash
apollo doctor                # Check Docker, RAM, tools, ports, /etc/hosts
apollo init                  # Clone or link darshan-raul/Apollo11 (add --prep to run ./prep.sh)
apollo cluster up            # Create apollo11 kind cluster (--single for low-RAM hosts)
apollo stage list            # Inspect stages, capabilities, and interactive labs
apollo stage up stage1       # Build images + apply stage1
apollo stage verify stage1   # Run stage1 acceptance checks (--tls for TLS checks)
apollo stage switch stage3   # Cleanly teardown active stage and deploy stage3
apollo stage lab stage6      # List/run interactive labs (observability-lab, slo-lab, etc.)
apollo status                # Show repo, active stage, and cluster nodes
apollo cluster down          # Delete local kind cluster
```

## Transparency Flags

- `--dry-run` — print the exact `git`, `kind`, and `bash stages/...` commands without executing anything.
- `--repo <path>` — explicitly point to an `Apollo11` checkout (auto-detected from cwd or `~/.apollo11/state.json` otherwise).
- `--verbose` — include extra diagnostics (e.g. TLS checks during verify).
