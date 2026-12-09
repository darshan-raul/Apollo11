---
title: "Stage 5: Payload Integration — Helm + Kustomize + GitHub Actions"
description: "Package the Stage 4 (probes + QoS + graceful SIGTERM) workloads as a versioned Helm chart for the local learning environment with Kustomize overlays for dev/staging/prod and a CI workflow that builds + pushes images to GHCR."
---

> **Verification status:** Helm/dev **174/174** and Kustomize/dev **163/163** on
> 2026-10-24 on the non-root images, with clean purges
> (`verification-runs/g1f-2026-10-24/`); Argo CD **74/74** on 2026-10-19,
> before the image changes (tracker G1d).
> Hosted CI passed on 2026-10-24 and published all 18 images to GHCR as
> `sha-<commit>` and `latest` (tracker G15). Release tag `v1.0.0` does not exist yet.

# Stage 5: Payload Integration

**Goal:** Make Apollo Airlines **deployable, versioned, and CI-driven**. The
Stage 4 workloads (6 app Deployments + 4 StatefulSets + PDBs + 13 SAs) are
packaged as a single Helm chart with Kustomize overlays for environment
variation, and a GitHub Actions workflow that lints, builds, and pushes
images to GHCR on every change to `main`.

| | |
|---|---|
| **New concept** | Helm chart structure, values templating, Kustomize base + overlays, GitHub Actions matrix builds, GHCR image registry, GitOps-ready packaging |
| **Workloads changed** | None at the workload level — Stage 5 is a packaging layer. All 10 workloads are unchanged from Stage 4. |
| **Workloads unchanged** | Probes, Guaranteed QoS, graceful SIGTERM, PDBs, 13 SAs, 3 PG + 1 Redis StatefulSets, seed jobs |
| **Code changes** | Same application behavior as Stage 4, on newer pinned base images and dependencies; images run as non-root UID 10001 (frontend: NGINX UID 101) |
| **Verify target** | **174 Helm checks / 163 Kustomize checks / 74 Argo CD checks** |

First verified 2026-08-22 on kind v1.35.0; latest runs are listed in the
verification status above. Each path completed a full purge with no namespace,
PVC, or related CRD residue. The root GitHub Actions workflow passes locally
(`bash test/ci.sh`) and on GitHub: run 40009537140 (2026-10-24) published all 18
Stage 5–7 images to GHCR. No release tag exists yet (tracker G15).

---

## What changed vs Stage 4

### 1. Helm chart (production deployment path)

The chart at `stages/stage5/helm/apollo11/` is a single source of truth
for the cluster. `helm install` provisions everything:

```
helm/apollo11/
├── Chart.yaml                          (metadata: name, version 1.0.0)
├── values.yaml                         (configurable defaults)
├── values-dev.yaml                     (env-specific: 1 replica, :latest tag, no PDBs)
├── values-staging.yaml                 (env-specific: 2 replicas, :latest tag, no PDBs)
├── values-prod.yaml                    (env-specific: 3 replicas, :v1.0.0 tag, full PDBs, GHCR pull)
├── bundles/
│   ├── envoy-gateway-install.yaml      (v1.5.0, 2.9MB — offline-friendly)
│   └── metallb-native.yaml             (v0.14.5, 67KB — offline-friendly)
└── templates/
    ├── _helpers.tpl                    (label, selector, name helpers)
    ├── config/
    │   ├── serviceaccount.yaml         (13 SAs; apply/bootstrap owns namespaces)
    │   ├── configmap.yaml
    │   └── secrets.yaml
    ├── infra/
    │   ├── postgres.yaml               (3 PG StatefulSets + headless + init SQL)
    │   └── redis.yaml                  (1 Redis StatefulSet + headless)
    ├── apps/
    │   ├── identity.yaml
    │   ├── flight.yaml
    │   ├── booking.yaml                (flagship tier: 200m/256Mi)
    │   ├── search.yaml
    │   └── notification.yaml
    ├── ui/
    │   └── frontend.yaml
    ├── pdb/
    │   └── pdb.yaml                    (booking-pdb, frontend-pdb)
    ├── jobs/
    │   └── seed.yaml                   (3 idempotent seed Jobs)
    └── gateway/
        ├── gateway.yaml                (GatewayClass + Gateway)
        ├── httproutes.yaml             (6 HTTPRoutes + 1 ReferenceGrant)
        ├── envoy-install.yaml          (renders bundles/envoy-gateway-install.yaml)
        ├── metallb.yaml                (IPAddressPool + L2Advertisement)
        └── metallb-install.yaml        (renders bundles/metallb-native.yaml)
```

**One `helm install` gives you:**

- 2 namespaces (`apollo-airlines-apps`, `apollo-airlines-ui`)
- 13 ServiceAccounts
- 3 Postgres StatefulSets + 3 headless SVCs + 3 init SQL ConfigMaps
- 1 Redis StatefulSet + 1 headless SVC
- 6 app Deployments + 1 frontend Deployment
- 2 PodDisruptionBudgets (booking, frontend)
- 3 idempotent seed Jobs
- Envoy Gateway install + GatewayClass + Gateway
- 6 HTTPRoutes + 1 cross-namespace ReferenceGrant
- MetalLB install + IPAddressPool + L2Advertisement

**Tunable via `values.yaml`:**

| Setting | Default | Purpose |
|---|---|---|
| `image.tag` | `latest` | Pin to a specific version (e.g. `v1.2.3`) |
| `image.repository` | `apollo11` | Override registry (e.g. `ghcr.io/darshan-raul/apollo11`) |
| `apps.<name>.replicas` | 2 | Per-app replica count |
| `apps.<name>.tier` | `default` | Resource tier: `default` (100m/128Mi), `flagship` (200m/256Mi), `low` (50m/64Mi), `edge` (50m/64Mi) |
| `pdb.enabled` | `true` | Toggle both PodDisruptionBudgets |
| `gateway.enabled` | `true` | Bundle the Envoy Gateway access stack |
| `metallb.enabled` | `true` | Bundle MetalLB |
| `metallb.ipPool.addresses` | `172.18.0.50-100` | LoadBalancer IP range |
| `gateway.hostSuffix` | `apollo.local` | Hostname suffix for all HTTPRoutes |

### 2. Kustomize overlays (dev-friendly alternative)

```
overlays/
├── base/
│   ├── kustomization.yaml
│   └── generated.yaml   # complete committed 63-resource plain base
├── dev/                 # 1 replica, tag=latest
├── staging/             # 2 replicas, tag=latest
└── prod/                # 3 replicas, tag=v1.0.0, +PDBs
```

The Kustomize base is a complete committed plain-manifest render of the
verified chart: configuration, 13 ServiceAccounts, four StatefulSets, all
Deployments/Services, seed Jobs, Gateway, routes, and MetalLB configuration.
The runtime path never calls `helm template`; it installs only the prerequisite
controller bundles before applying the selected overlay.

### 3. GitHub Actions CI

`.github/workflows/main.yml` (replaces the stock "Hello, world" stub):

1. **Lint job** — runs `test/ci.sh`: `test/generated.py --check`, `helm lint`, `helm template` and `kubectl kustomize` for every environment of Stages 5–7, `argocd/scripts/validate.sh`, `go test -race`, the compare lab, and `shellcheck` on the scripts.
2. **Build job** — 18-job matrix (6 services × Stages 5, 6, 7) using `docker/build-push-action@v6` with GHA cache, then a Trivy scan that fails on fixable HIGH/CRITICAL findings. Frontend gets `VITE_*` URLs from `values.yaml` injected as build args. On `main`/tag pushes the scanned image is saved as an artifact.
3. **Publish job** — Only on `main` push or `v*` tag: loads the scanned artifact and pushes lowercase GHCR paths
   with `:sha-<7-char commit>`, `:latest` on main, and the actual `:v*` release tag. Images are single-platform (amd64).

Nothing in the workflow writes back to Git; promoting an image is a manual commit.
In a fork, change `IMAGE_PREFIX` to your own lowercase namespace or the publish
job fails with `denied`.

No deploy step — ArgoCD (separate tooling, see section 4 below) handles deploys from GHCR.

### 4. ArgoCD GitOps module

`argocd/` (see `argocd/README.md` for the full architecture and
`argocd/DEMO.md` for the step-by-step walkthrough):

1. **Platform layer** — one shared GatewayClass/MetalLB pool, PriorityClasses, plus dedicated
   dev, staging, and prod namespace pairs.
2. **AppProject** `apollo-airlines` — security boundary restricting tenant
   Applications to those six namespaces and denying cluster-scoped resources.
3. **Three Applications** — `apollo11-dev` (automated sync), `apollo11-staging`
   (automated), `apollo11-prod` (manual sync, `v1.0.0` image).
4. **Install** — vendored Argo CD v3.5.1 via `bash argocd/install.sh --offline`.
5. **Bootstrap** — `bash argocd/scripts/bootstrap.sh --sync` registers
   the project + apps and force-syncs dev + staging.
6. **Verify** — `bash argocd/scripts/verify.sh` runs 74 GitOps checks.
7. **Teardown** — `bash argocd/scripts/teardown.sh [--full|--purge]`.

The ArgoCD module is **optional** — `apply.sh` + the CI workflow alone
are a complete Stage 5. ArgoCD is the production delivery layer for
clusters that have one.

Behaviour to know before operating it:

- **Parameters beat value files.** Each Application sets `image.repository`,
  `image.tag`, the namespaces and platform toggles as `helm.parameters`, and
  Argo CD ranks parameters above `valueFiles`. Editing `image.tag` in
  `values-<env>.yaml` changes nothing under Argo CD; change the parameter in
  `argocd/applications/<env>.yaml`. (`argocd/DEMO.md` §6.2 edits the values
  file; that step has no effect.)
- **Applications are not GitOps-managed.** `bootstrap.sh` applies them with
  `kubectl`, so re-run it after editing `argocd/applications/*.yaml`.
- **No rollback while auto-sync is on.** `argocd app rollback apollo11-dev`
  fails with `rollback cannot be initiated when auto-sync is enabled`
  (`argocd/DEMO.md` §6.3 assumes otherwise). Revert Git, or run
  `argocd app set apollo11-dev --sync-policy none` first.
- **Prod's `v1.0.0` image does not exist yet**, so syncing `apollo11-prod`
  unchanged ends `Degraded` with `ImagePullBackOff`.

Hands-on guides with expected output and break/fix drills live on the course
site: Operate Helm, Operate Kustomize, Operate GitHub Actions CI and Operate
Argo CD (`docs/operate/` in the apollo11-docs repo).

---

## Environment Comparison

| Setting | Dev | Staging | Prod |
|---|---|---|---|
| **Deployment path** | Kustomize overlay (`apply.sh --mode kustomize --env dev`) | Kustomize overlay (`--env staging`) | Helm chart (recommended) or Kustomize (`--env prod`) |
| **Replicas per app** | 1 | 2 | 3 |
| **Image tag** | `:latest` | `:latest` | `:v1.0.0` (pinned) |
| **PodDisruptionBudgets** | No | No | Yes (`minAvailable: 2`) |
| **Access stack** | Yes (via chart components during `apply.sh`) | Yes | Yes |
| **StatefulSets** | Yes | Yes | Yes |
| **Cost** | Lowest | Medium | Highest |

**Dev** is the cheapest cluster — 1 replica each, latest image tag, no PDBs.
Use it for local iteration and feature branches.

**Staging** mirrors prod's default replica count but with rolling `:latest`
images. Use it for integration testing.

**Prod** is the recommended Helm install with pinned tags, 3 replicas, and
PDBs for booking + frontend. Use it for the actual production cluster.

---

## Usage

### Helm (production path)

```bash
cd stages/stage5

# One-shot install with defaults (values.yaml, tag=latest)
bash scripts/apply.sh

# Use the env-specific values file
bash scripts/apply.sh --env dev       # values-dev.yaml — 1 replica, :latest tag
bash scripts/apply.sh --env staging   # values-staging.yaml — 2 replicas, :latest
bash scripts/apply.sh --env prod      # values-prod.yaml — 3 replicas, :v1.0.0, GHCR (needs a v1.0.0 release tag; see tracker G15)

# Override the tag the env file pins
bash scripts/apply.sh --env prod --tag v1.2.3

# Skip the docker build step (use pre-loaded images)
bash scripts/apply.sh --skip-build

# Tear down
bash scripts/teardown.sh                # uninstall the helm release
bash scripts/teardown.sh --purge        # also delete namespaces + access stack
```

### Kustomize (dev-friendly path)

```bash
cd stages/stage5

# Dev overlay (1 replica, :latest tag)
bash scripts/apply.sh --mode kustomize --env dev

# Staging overlay
bash scripts/apply.sh --mode kustomize --env staging

# Prod overlay
bash scripts/apply.sh --mode kustomize --env prod

# Tear down
bash scripts/teardown.sh --mode kustomize --env dev
```

### Verify

```bash
cd stages/stage5

# Auto-detect mode
bash scripts/verify.sh

# Explicit
bash scripts/verify.sh --mode helm
bash scripts/verify.sh --mode kustomize --env prod
```

### CI

Push to `main` or open a PR — the workflow at `.github/workflows/main.yml`
runs lint + build automatically. On `main` pushes it also pushes to GHCR.

### ArgoCD (GitOps, optional)

```bash
cd stages/stage5/argocd

# One-time: install ArgoCD into the cluster
bash install.sh

# Register the project + 3 applications, force-sync dev + staging
bash scripts/bootstrap.sh --sync

# Verify (74 GitOps checks)
bash scripts/verify.sh

# Teardown
bash scripts/teardown.sh                # remove 3 applications
bash scripts/teardown.sh --full         # also remove ArgoCD system
bash scripts/teardown.sh --purge        # also remove cluster-scoped CRDs
```

See `argocd/DEMO.md` for the 101 walkthrough.

---

## Labs: break and recover a release

Both labs start from a Helm install (`bash scripts/apply.sh --mode helm --env dev`).

### Lab 1: a failed upgrade and `helm rollback`

**Build and inspect.** Read the release's history and note the deployed
revision:

```bash
helm history apollo11 -n apollo-airlines-apps
```

**Break.** Upgrade with an image tag that does not exist, the kind of typo a
values file can carry:

```bash
helm upgrade apollo11 helm/apollo11 -n apollo-airlines-apps --reuse-values \
  --set image.tag=missing-release-lab --wait --timeout 90s
```

The command fails after 90 seconds. Diagnose it with the evidence ladder:

```bash
helm status apollo11 -n apollo-airlines-apps          # STATUS: failed
kubectl get pods -n apollo-airlines-apps -l app=search
kubectl describe pod -n apollo-airlines-apps -l app=search | grep -A3 Events
```

The new Pods show `ErrImagePull` or `ImagePullBackOff`. The old Pods keep
serving, because the rolling update never removes a ready Pod before its
replacement is ready.

**Recover.** Roll back to the revision you noted, then prove behavior:

```bash
helm rollback apollo11 <revision> -n apollo-airlines-apps --wait --timeout 5m
helm history apollo11 -n apollo-airlines-apps          # newest: "Rollback to <revision>"
helm test apollo11 -n apollo-airlines-apps --logs
```

A rollback creates a **new** revision whose content equals the old one; Helm
never rewrites history. Calls through the Gateway can return 502 for a short
time after the rollback while Envoy picks up the new endpoints, even though
in-cluster calls already succeed; retry the edge check before deciding the
rollback failed. `helm test` runs the chart's smoke-test Pod
(`templates/tests/smoke-test.yaml`), which checks identity readiness, the flight
inventory and the frontend from inside the cluster.

`bash scripts/release-lab.sh` runs the same sequence and checks each step.

### Lab 2: the same change in Helm and Kustomize

```bash
bash scripts/compare-lab.sh
```

It renders dev and prod with both tools, showing that each environment changes
replicas, image source and PDBs. Then it makes one change, three `search`
replicas in dev, once with `helm template --set apps.search.replicas=3` and once
with a Kustomize overlay containing a `replicas:` patch, and checks that both
renders agree. It needs no cluster; CI runs it.

### Explain

1. Why did traffic keep flowing while the release was `failed`?
2. What does `helm rollback` create, and why is that better than editing history?
3. What does `helm test` prove that `helm status: deployed` does not?
4. Where does an environment difference live in Helm, and where in Kustomize?

---

## Files

```
stage5/
├── code/                            # snapshot of stages/stage4/code/
│   ├── identity/                    (Python/FastAPI)
│   ├── flight/                      (Go/Gin)
│   ├── booking/                     (Go/Gin — flagship)
│   ├── search/                      (Go/Gin)
│   ├── notification/                (Go/Gin)
│   └── frontend/                    (React/Tailwind → NGINX)
├── helm/apollo11/                   # Helm chart
│   ├── Chart.yaml
│   ├── values.yaml
│   ├── bundles/                     (Envoy + MetalLB install YAMLs)
│   └── templates/                   (19 templates)
├── overlays/                        # Kustomize overlays
│   ├── base/                        (complete 63-resource plain manifest base)
│   ├── dev/
│   ├── staging/
│   └── prod/
├── scripts/
│   ├── apply.sh                     (mode-aware: helm or kustomize)
│   ├── teardown.sh                  (symmetric teardown + --purge)
│   ├── verify.sh                    (153 Helm / 142 Kustomize checks)
│   └── build-images.sh              (6 services + frontend with VITE_*)
├── argocd/                          # GitOps delivery layer (optional)
│   ├── README.md                    (concepts + architecture)
│   ├── ARGOCD.md                    (complete ArgoCD reference guide)
│   ├── DEMO.md                      (101 walkthrough)
│   ├── install.sh                   (vendored Argo CD v3.5.1 install)
│   ├── uninstall.sh                 (ArgoCD removal)
│   ├── bundles/                     (offline install manifest)
│   ├── platform/                    (shared cluster resources + six namespaces)
│   ├── projects/
│   │   └── project.yaml             (AppProject: apollo-airlines)
│   ├── applications/
│   │   ├── dev.yaml                 (auto-sync, values-dev.yaml)
│   │   ├── staging.yaml             (auto-sync, values-staging.yaml)
│   │   └── prod.yaml                (manual sync, values-prod.yaml, pinned v1.0.0)
│   └── scripts/
│       ├── bootstrap.sh             (install + project + 3 apps, idempotent)
│       ├── validate.sh              (static environment-isolation gate)
│       ├── verify.sh                (74 live GitOps checks)
│       └── teardown.sh              (apps-only, --full, --purge)
├── ../../.github/workflows/main.yml # active CI: lint + matrix build + GHCR push
└── README.md                        (this file)
```

---

## What is *not* in Stage 5

These are reserved for later stages:

- **Observability** (Prometheus, Grafana, OpenTelemetry) — Stage 6
- **Auto-scaling** (HPA, VPA) and Redis caching — Stage 7
- **RBAC hardening, SecurityContext, OPA, Vault** — Stage 8
- **Cloud provisioning** (EKS/GKE via Terraform) — Stage 9
- **Service mesh, progressive delivery, chaos testing** — Stage 10
- **Custom operator, k3s, KEDA** — Stage 11

---

## What's Next

Stage 6 adds **observability** — Prometheus scrapes `/metrics` from each
service, Grafana dashboards visualise booking latency, and OpenTelemetry
propagates trace IDs across service boundaries.

## Local HTTPS and certificate ownership

The canonical Gateway offers HTTP on port 80 and HTTPS on port 443. Frontend
API URLs are now baked as HTTPS; rebuild images before switching snapshots.
The certificate Secret is generated at installation time and preserved across
reapplication. It is not part of Helm release ownership or the Kustomize base.
Use `bash scripts/generate-certs.sh --rotate` to renew it deliberately.

Export `KUBE_CONTEXT=kind-apollo11` (or `kind-apollo11-dev`) before using the
scripts. For a manual Helm/Kustomize install, create both application namespaces
and run the certificate generator before submitting Gateway resources. Argo CD
bootstrap prepares separate certificates in each tenant's namespaces.

Extract the public certificate, then check the actual DNS hostname and trust:

```bash
kubectl --context "$KUBE_CONTEXT" -n apollo-airlines-apps get secret apollo-edge-tls \
  -o jsonpath='{.data.tls\.crt}' | base64 -d > /tmp/apollo-ca.crt
gateway_ip=$(kubectl --context "$KUBE_CONTEXT" -n envoy-gateway-system get service \
  -l gateway.envoyproxy.io/owning-gateway-name=apollo-gateway \
  -o jsonpath='{.items[0].status.loadBalancer.ingress[0].ip}')
curl --cacert /tmp/apollo-ca.crt --resolve "identity.apollo.local:443:$gateway_ip" \
  https://identity.apollo.local/healthz
```

Add the Gateway address and all five hostnames to local name resolution before
using the browser. Trust the local certificate using your browser/OS's local
certificate facility, then open `https://frontend.apollo.local`. Verify login,
flight search, and a reversible booking in the browser's Network panel: all API
requests must use HTTPS. A successful HTML response alone does not establish
that behavior. `curl -k` skips trust verification and is only a diagnostic.

Delete the apps-namespace certificate to break the HTTPS listener. HTTP should
remain available. Re-run the certificate generator and require a trusted HTTPS
response plus login/search recovery. If the old certificate was deleted,
extract the replacement and update local trust. Teardown removes the runtime
certificate when it deletes the owned namespace.

## CI and published image contract

CI validates Stages 5–7, runs review regressions and Go tests, renders every
Helm/Kustomize environment, checks stage shell scripts, and scans each built
image with Trivy (fixable HIGH/CRITICAL findings block publication). It publishes
the exact scanned artifact, without rebuilding it in the publication job.

Images now use `ghcr.io/darshan-raul/apollo11/stageN/SERVICE:TAG`, where N matches
this stage. Production Helm values and Kustomize names follow that layout.
Do not substitute a Stage 5 image for Stage 6 telemetry or Stage 7 caching.
Run `bash test/ci.sh` from the repository root for local validation; install
Python/PyYAML, Go, Helm 4, kubectl and shellcheck first. CI pins Helm v4.3.1,
kubectl v1.37.1 and Trivy v0.75.0 to match the local verification runs; the
script prints the versions it used and refuses Helm 3, whose rendering
whitespace differs from the committed `generated.yaml` files. Every push to `main`
publishes `sha-<commit>` and `latest` tags; the `v1.0.0` tag that
`values-prod.yaml` pins does not exist until a `v1.0.0` Git tag is pushed
(tracker G15).
