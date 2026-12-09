# Launchpad — Author Before Bootstrap: containerise `search`

Before you rely on the ten Dockerfiles in `stages/launchpad/code/*`, write one yourself. In this lab you take the real `search` service source (Go/Gin, `stages/launchpad/code/search`) and:

1. write a multi-stage `Dockerfile` and a `.dockerignore`;
2. write a Compose service (`search-lab`) that runs your image hardened, health-checked, and attached to the running Launchpad network so it can reach `flight` by name;
3. prove it works: `/readyz` returns `200` and `/api/search` returns results through `flight`.

`search` only depends on `flight` (`FLIGHT_SERVICE_URL`, `main.go:23`), so no database is needed.

## Workspace setup

From the `Apollo11` repository root. `work/` is your scratch area; do not edit `stages/`.

```bash
mkdir -p learner-work/launchpad/work
cp -R stages/launchpad/code/search learner-work/launchpad/work/search
rm learner-work/launchpad/work/search/Dockerfile learner-work/launchpad/work/search/.dockerignore
cp learner-work/launchpad/starter/search/Dockerfile learner-work/launchpad/starter/search/.dockerignore \
   learner-work/launchpad/work/search/
cp learner-work/launchpad/starter/compose.yaml learner-work/launchpad/work/
```

> **Git note:** `work/` is meant to be git-ignored, like `learner-work/stage*/work/`. That requires `.gitignore` to re-include `learner-work/launchpad/{README.md,starter/,solution/,check.sh}`. Until it does, run `git status --short learner-work/` to see what Git tracks.

## Requirements

### 1. `work/search/Dockerfile`

| Requirement | Why |
|---|---|
| Two stages: a named Go builder (`FROM golang:1.22-alpine AS builder`) and a small runtime (`alpine:3.19`) | The compiler is needed to build, not to run |
| `COPY go.mod go.sum ./` then `RUN go mod download` **before** `COPY . .` | Editing `main.go` reuses the cached module layer |
| `RUN CGO_ENABLED=0 GOOS=linux go build -o /search-service` | A static binary runs on plain Alpine |
| `COPY --from=builder --chown=<user>:<group> …` | Only the binary reaches the final image |
| A non-root `USER` | Matches the Launchpad hardening (`verify.sh` checks uid > 0) |
| `EXPOSE 8083` | Documents the port; it does not publish it |
| `CMD ["/app/search-service"]` (exec form) | The binary is PID 1 and receives `SIGTERM` from `docker stop` |
| No `ENV`/`ARG` with passwords, secrets or `DATABASE_URL` | Anything in `ENV` is visible in `docker history` / `docker inspect` |

### 2. `work/search/.dockerignore`

At minimum exclude `.git` and `.env`.

### 3. `work/compose.yaml`

Service `search-lab`:

| Key | Value |
|---|---|
| `build.context` | `./search` |
| `ports` | `"18083:8083"` (host 8083 is already Launchpad's `search`) |
| `environment` | `FLIGHT_SERVICE_URL: http://flight:8081`, `PORT: "8083"` |
| Hardening | `read_only: true`, `tmpfs: [/tmp]`, `cap_drop: [ALL]`, `security_opt: [no-new-privileges:true]` |
| `healthcheck.test` | `["CMD", "wget", "-q", "-O", "-", "http://127.0.0.1:8083/readyz"]` |
| `networks` | a network declared `external: true` with `name: launchpad_apollo-airlines` |

`depends_on` cannot point at a service in another Compose project, so this lab joins the existing network instead. `/readyz` reports `503` while `flight` is unreachable.

## Validate offline

```bash
bash learner-work/launchpad/check.sh                     # your work/
bash learner-work/launchpad/check.sh learner-work/launchpad/starter   # expected to fail
bash learner-work/launchpad/check.sh --solution          # reference
```

## Validate live

Start Launchpad first (`cd stages/launchpad && cp -n .env.example .env && docker compose up --build --wait -d`), then from the repo root:

```bash
bash learner-work/launchpad/check.sh --live          # builds, starts, probes, then removes search-lab
bash learner-work/launchpad/check.sh --live --keep   # leaves it running for you to inspect
```

`--live` builds from a clean copy of `stages/launchpad/code/search` plus *your* `Dockerfile`, `.dockerignore` and `compose.yaml`. It checks: valid `docker compose config`, a healthy container, image size under 60 MB, a non-root uid, a read-only rootfs, `/readyz` = 200 and `/api/search` returning `results`.

To run it by hand:

```bash
cd learner-work/launchpad/work
docker compose -p search-lab up -d --build --wait
docker compose -p search-lab ps
curl -s localhost:18083/readyz
curl -s 'localhost:18083/api/search?origin=JFK' | jq '.total'
docker compose -p search-lab down --rmi local
```

## Stretch: containerise `identity` (Python)

Copy `stages/launchpad/code/identity` the same way and write its Dockerfile:

- use `python:3.12-slim`;
- copy `requirements.txt` and run `pip install --no-cache-dir` before copying the code;
- set `PYTHONUNBUFFERED=1` so logs reach `docker logs` straight away;
- use a non-root user;
- use `CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8080"]`.

Then change `--host` to `127.0.0.1` and explain why the healthcheck still passes but the host and other containers get `Connection refused`. There is no checker for the stretch goal. Compare with `stages/launchpad/code/identity/Dockerfile`.
