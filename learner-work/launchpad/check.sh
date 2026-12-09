#!/usr/bin/env bash
# learner-work/launchpad/check.sh — validate the "containerise search" lab.
#
# Offline (default): static checks on Dockerfile, .dockerignore and compose.yaml.
# --live:            also build the image, start it next to the Launchpad stack,
#                    and probe it. Needs Docker and a running Launchpad stack.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SEARCH_SRC="${REPO_ROOT}/stages/launchpad/code/search"
LAB_PROJECT="search-lab"
LAB_NETWORK="launchpad_apollo-airlines"

usage() {
  printf 'Usage: %s [--solution | <lab-dir>] [--live] [--keep]\n' "$0"
  printf '  --solution  Validate the reference files in solution/\n'
  printf '  <lab-dir>   Validate a specific directory (default: work/)\n'
  printf '              It must contain compose.yaml and search/{Dockerfile,.dockerignore}\n'
  printf '  --live      Also build, run and probe the image (needs Docker + Launchpad running)\n'
  printf '  --keep      With --live, leave the search-lab container running afterwards\n'
}

TARGET_DIR=""
USE_SOLUTION=false
LIVE=false
KEEP=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --solution) USE_SOLUTION=true; shift ;;
    --live) LIVE=true; shift ;;
    --keep) KEEP=true; shift ;;
    --help|-h) usage; exit 0 ;;
    -*) printf 'Unknown option: %s\n' "$1" >&2; usage >&2; exit 2 ;;
    *)
      if [[ -z "${TARGET_DIR}" ]]; then TARGET_DIR="$1"; shift
      else printf 'Unexpected argument: %s\n' "$1" >&2; usage >&2; exit 2; fi
      ;;
  esac
done

if [[ "${USE_SOLUTION}" == true ]]; then
  if [[ -n "${TARGET_DIR}" ]]; then
    printf 'Cannot combine --solution with a directory argument.\n' >&2
    exit 2
  fi
  TARGET_DIR="${SCRIPT_DIR}/solution"
elif [[ -z "${TARGET_DIR}" ]]; then
  TARGET_DIR="${SCRIPT_DIR}/work"
fi

if [[ ! -d "${TARGET_DIR}" ]]; then
  printf 'FAIL: directory not found: %s\n' "${TARGET_DIR}" >&2
  printf 'Hint: follow "Workspace setup" in %s/README.md\n' "${SCRIPT_DIR}" >&2
  exit 1
fi

command -v python3 >/dev/null 2>&1 || {
  printf 'FAIL: python3 (with PyYAML) is required.\n' >&2
  exit 1
}

# ── Offline checks ────────────────────────────────────────────────────────────
python3 - "${TARGET_DIR}" "${LAB_NETWORK}" <<'PY'
import pathlib
import re
import sys

try:
    import yaml
except ImportError:
    print("FAIL: PyYAML is missing (pip install pyyaml or install python3-yaml)")
    sys.exit(1)

target = pathlib.Path(sys.argv[1])
lab_network = sys.argv[2]
errors = []
passes = 0


def ok(msg):
    global passes
    passes += 1
    print(f"PASS: {msg}")


def bad(msg):
    errors.append(msg)
    print(f"FAIL: {msg}")


def check(cond, msg):
    ok(msg) if cond else bad(msg)


# ---- Dockerfile ----
dockerfile = target / "search" / "Dockerfile"
if not dockerfile.is_file():
    bad(f"{dockerfile} exists")
    instructions = []
else:
    ok("search/Dockerfile exists")
    raw = dockerfile.read_text()
    # Join line continuations, drop comments and blank lines.
    joined = re.sub(r"\\\s*\n", " ", raw)
    instructions = []
    for line in joined.splitlines():
        s = line.strip()
        if not s or s.startswith("#"):
            continue
        parts = s.split(None, 1)
        instructions.append((parts[0].upper(), parts[1] if len(parts) > 1 else ""))

if dockerfile.is_file() and not instructions:
    bad("Dockerfile contains instructions (only TODO comments found)")

if instructions:
    froms = [i for i, (k, _) in enumerate(instructions) if k == "FROM"]
    check(len(froms) >= 2, "Dockerfile has at least two stages (multi-stage build)")
    if froms:
        first_from = instructions[froms[0]][1]
        check(re.search(r"\s+AS\s+\S+", first_from, re.I) is not None,
              "first stage is named (FROM ... AS <name>)")
        check("golang" in first_from.lower(), "first stage uses a Go image to compile")
    if len(froms) >= 2:
        last_from = instructions[froms[-1]][1].lower()
        check("golang" not in last_from, "final stage does not ship the Go toolchain")
        builder = instructions[froms[0]:froms[-1]]
        final = instructions[froms[-1]:]
    else:
        builder, final = instructions, instructions

    copy_mod = next((i for i, (k, v) in enumerate(builder)
                     if k == "COPY" and "go.mod" in v and "go.sum" in v), None)
    mod_dl = next((i for i, (k, v) in enumerate(builder)
                   if k == "RUN" and "go mod download" in v), None)
    copy_all = next((i for i, (k, v) in enumerate(builder)
                     if k == "COPY" and re.match(r"^(--\S+\s+)*\.\s+\.?/?\S*$", v.strip())), None)
    check(copy_mod is not None, "builder copies go.mod and go.sum on their own")
    check(mod_dl is not None, "builder runs go mod download")
    check(copy_mod is not None and mod_dl is not None and copy_all is not None
          and copy_mod < mod_dl < copy_all,
          "dependency layer comes before COPY . . (cache-friendly order)")
    check(any(k == "RUN" and "CGO_ENABLED=0" in v and "go build" in v for k, v in builder),
          "builder compiles a static binary (CGO_ENABLED=0 go build)")
    check(any(k == "COPY" and "--from=" in v for k, v in final),
          "final stage copies the binary with COPY --from=")

    users = [v.strip() for k, v in final if k == "USER"]
    check(bool(users) and users[-1].split(":")[0] not in ("root", "0"),
          "final stage switches to a non-root USER")

    starts = [(k, v.strip()) for k, v in final if k in ("CMD", "ENTRYPOINT")]
    check(bool(starts) and starts[-1][1].startswith("["),
          "start command uses exec form (CMD [\"...\"])")

    leaked = [v for k, v in instructions
              if k in ("ENV", "ARG") and re.search(r"PASSWORD|SECRET|DATABASE_URL|TOKEN", v, re.I)]
    check(not leaked, "no credentials or DATABASE_URL baked into ENV/ARG")

    exposes = " ".join(v for k, v in final if k == "EXPOSE")
    check("8083" in exposes, "final stage documents EXPOSE 8083")

# ---- .dockerignore ----
ignore = target / "search" / ".dockerignore"
if ignore.is_file():
    entries = {l.strip() for l in ignore.read_text().splitlines()
               if l.strip() and not l.strip().startswith("#")}
    check(".git" in entries, ".dockerignore excludes .git")
    check(".env" in entries or "*.env" in entries or ".env*" in entries,
          ".dockerignore excludes .env")
else:
    bad(f"{ignore} exists")

# ---- compose.yaml ----
compose_path = target / "compose.yaml"
if not compose_path.is_file():
    bad(f"{compose_path} exists")
    compose = {}
else:
    try:
        compose = yaml.safe_load(compose_path.read_text()) or {}
        ok("compose.yaml parses as YAML")
    except yaml.YAMLError as exc:
        bad(f"compose.yaml parses as YAML ({exc})")
        compose = {}

svc = ((compose.get("services") or {}).get("search-lab")) or {}
check(bool(svc), "compose.yaml defines service search-lab")
if svc:
    build = svc.get("build")
    ctx = build if isinstance(build, str) else (build or {}).get("context")
    check(str(ctx).rstrip("/") in ("./search", "search"), "build context is ./search")

    ports = [str(p) for p in (svc.get("ports") or [])]
    check("18083:8083" in ports, 'publishes "18083:8083"')

    env = svc.get("environment") or {}
    if isinstance(env, list):
        env = dict(item.split("=", 1) for item in env if "=" in item)
    check(env.get("FLIGHT_SERVICE_URL") == "http://flight:8081",
          "FLIGHT_SERVICE_URL is http://flight:8081 (service name, not localhost)")
    check(env.get("PORT") == "8083", 'PORT is the string "8083"')

    check(svc.get("read_only") is True, "read_only: true")
    check("/tmp" in [str(t).split(":")[0] for t in (svc.get("tmpfs") or [])]
          or svc.get("tmpfs") == "/tmp", "tmpfs includes /tmp")
    check("ALL" in (svc.get("cap_drop") or []), "cap_drop includes ALL")
    check(any(str(o).replace(" ", "") in ("no-new-privileges:true", "no-new-privileges")
              for o in (svc.get("security_opt") or [])), "security_opt sets no-new-privileges")

    hc = svc.get("healthcheck") or {}
    test = hc.get("test")
    test_s = " ".join(test) if isinstance(test, list) else str(test or "")
    check("/readyz" in test_s and "8083" in test_s, "healthcheck probes :8083/readyz")

    nets = svc.get("networks") or []
    net_names = list(nets.keys()) if isinstance(nets, dict) else list(nets)
    top_nets = compose.get("networks") or {}
    joined_external = False
    for n in net_names:
        spec = top_nets.get(n) or {}
        if spec.get("external") is True and spec.get("name", n) == lab_network:
            joined_external = True
    check(joined_external, f"joins the external network {lab_network}")

print()
print(f"Offline checks: {passes} passed, {len(errors)} failed")
sys.exit(1 if errors else 0)
PY

if [[ "${LIVE}" != true ]]; then
  printf 'Tip: re-run with --live to build and probe the image against the running Launchpad stack.\n'
  exit 0
fi

# ── Live checks ───────────────────────────────────────────────────────────────
for c in docker curl; do
  command -v "$c" >/dev/null 2>&1 || { printf 'FAIL: %s is required for --live\n' "$c" >&2; exit 1; }
done
if ! docker network inspect "${LAB_NETWORK}" >/dev/null 2>&1; then
  printf 'FAIL: network %s not found. Start Launchpad first:\n' "${LAB_NETWORK}" >&2
  printf '  (cd stages/launchpad && docker compose up --build --wait -d)\n' >&2
  exit 1
fi

# Build from a clean copy of the real source plus the learner's Dockerfile, so
# edits to the service code cannot make the check pass.
STAGE_DIR="$(mktemp -d)"
cleanup() {
  if [[ "${KEEP}" != true ]]; then
    docker compose -p "${LAB_PROJECT}" -f "${STAGE_DIR}/compose.yaml" down --rmi local >/dev/null 2>&1 || true
  fi
  rm -rf "${STAGE_DIR}"
}
trap cleanup EXIT

mkdir -p "${STAGE_DIR}/search"
cp -R "${SEARCH_SRC}/." "${STAGE_DIR}/search/"
rm -f "${STAGE_DIR}/search/Dockerfile" "${STAGE_DIR}/search/.dockerignore"
cp "${TARGET_DIR}/search/Dockerfile" "${TARGET_DIR}/search/.dockerignore" "${STAGE_DIR}/search/"
cp "${TARGET_DIR}/compose.yaml" "${STAGE_DIR}/compose.yaml"

compose=(docker compose -p "${LAB_PROJECT}" -f "${STAGE_DIR}/compose.yaml")
live_fail=0
lpass() { printf 'PASS: %s\n' "$1"; }
lfail() { printf 'FAIL: %s\n' "$1"; live_fail=$((live_fail + 1)); }

if "${compose[@]}" config -q; then lpass "docker compose config is valid"; else lfail "docker compose config is valid"; exit 1; fi

if "${compose[@]}" up -d --build --wait --wait-timeout 180; then
  lpass "image builds and search-lab becomes healthy"
else
  lfail "image builds and search-lab becomes healthy"
  "${compose[@]}" ps -a || true
  "${compose[@]}" logs --tail=40 || true
  exit 1
fi

cid="$("${compose[@]}" ps -q search-lab)"
image_id="$(docker inspect -f '{{.Image}}' "${cid}")"
size_bytes="$(docker image inspect -f '{{.Size}}' "${image_id}")"
size_mb=$((size_bytes / 1024 / 1024))
if (( size_mb < 60 )); then lpass "final image is small (${size_mb} MB < 60 MB)"; else lfail "final image is small (${size_mb} MB, expected < 60 MB)"; fi

uid="$("${compose[@]}" exec -T search-lab id -u 2>/dev/null | tr -d '[:space:]')"
if [[ "${uid}" =~ ^[0-9]+$ ]] && (( uid > 0 )); then lpass "process runs as non-root (uid ${uid})"; else lfail "process runs as non-root (uid '${uid}')"; fi

ro="$(docker inspect -f '{{.HostConfig.ReadonlyRootfs}}' "${cid}")"
[[ "${ro}" == "true" ]] && lpass "root filesystem is read-only" || lfail "root filesystem is read-only"

code="$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18083/readyz || true)"
[[ "${code}" == "200" ]] && lpass "GET :18083/readyz returns 200 (flight reachable by name)" || lfail "GET :18083/readyz returns 200 (got ${code})"

body="$(curl -s 'http://127.0.0.1:18083/api/search?origin=JFK' || true)"
if [[ "${body}" == *'"results"'* ]]; then lpass "GET :18083/api/search returns results"; else lfail "GET :18083/api/search returns results"; fi

printf '\nLive checks: %d failed\n' "${live_fail}"
if [[ "${KEEP}" == true ]]; then
  printf 'search-lab left running (project %s). Remove with:\n' "${LAB_PROJECT}"
  printf '  docker compose -p %s down --rmi local\n' "${LAB_PROJECT}"
fi
(( live_fail == 0 ))
