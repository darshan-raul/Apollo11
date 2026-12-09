# Stage 1 — Author, deploy, and debug (`booking-lab`)

Two exercises on the running Stage 1 airline:

1. **Authoring:** write a ConfigMap, Deployment and ClusterIP Service for a second copy of `booking`, called `booking-lab`. Check the files offline, apply them to the cluster, then prove they work.
2. **Mystery faults:** `mystery-faults.sh` breaks the live airline in one of six ways without telling you which. Diagnose it with the evidence ladder, fix it, and verify.

`booking-lab` uses its own names and labels (`booking-lab`, `booking-lab-config`, `app: booking-lab`). Applying it never replaces the live `booking` Deployment or Service. It shares the `booking` ServiceAccount and the `apollo-airlines-secrets` Secret, so it must live in `apollo-airlines`.

## Part 1: author `booking-lab`

### Workspace setup

`work/` is git-ignored. Edit the copies there:

```bash
mkdir -p learner-work/stage1/work
cp learner-work/stage1/starter/*.yaml learner-work/stage1/work/
```

Use the cluster as your reference instead of copying from the live files:

```bash
kubectl explain deployment.spec.template.spec.containers.envFrom
kubectl explain deployment.spec.template.spec.containers.env.valueFrom.secretKeyRef
kubectl explain service.spec.type
kubectl get cm apollo-airlines-config -n apollo-airlines -o yaml
kubectl create deployment scratch --image=apollo11/booking:latest --port=8082 --dry-run=client -o yaml
```

### Requirements

1. **`booking-cm.yaml` (`ConfigMap`)**
   - `metadata.name: booking-lab-config`, `metadata.namespace: apollo-airlines`
   - `data`: `PORT: "8082"`, plus `FLIGHT_SERVICE_URL`, `IDENTITY_SERVICE_URL` and `NOTIFICATION_SERVICE_URL` with the same values as in `apollo-airlines-config`
2. **`booking-dep.yaml` (`Deployment`)**
   - `metadata.name: booking-lab`, namespace `apollo-airlines`, `replicas: 2`
   - `spec.selector.matchLabels` and `spec.template.metadata.labels`: `app: booking-lab`
   - `serviceAccountName: booking`
   - container `booking`: image `apollo11/booking:latest`, `imagePullPolicy: IfNotPresent`, `containerPort: 8082`
   - `envFrom` the `booking-lab-config` ConfigMap
   - `env`, in this order: `POSTGRES_PASSWORD` from Secret `apollo-airlines-secrets`, then `DATABASE_URL: postgresql://postgres:$(POSTGRES_PASSWORD)@booking-db:5432/booking?sslmode=disable`, and `JWT_SECRET` from the same Secret
   - `livenessProbe` HTTP `GET /healthz` on `8082`; `readinessProbe` HTTP `GET /readyz` on `8082`
3. **`booking-svc.yaml` (`Service`)**
   - `metadata.name: booking-lab`, namespace `apollo-airlines`, `type: ClusterIP`
   - `selector: {app: booking-lab}`, `port: 8082`, `targetPort: 8082`, no `nodePort`

### Check offline

```bash
bash learner-work/stage1/check.sh                  # validates work/
bash learner-work/stage1/check.sh --solution       # the reference solution passes
```

`check.sh` needs `python3` with PyYAML (`python3 -m pip install --user pyyaml`).

### Deploy what you wrote (Stage 1 must be running)

```bash
kubectl apply --dry-run=server -f learner-work/stage1/work/
kubectl apply -f learner-work/stage1/work/
kubectl -n apollo-airlines rollout status deploy/booking-lab --timeout=120s
kubectl -n apollo-airlines get deploy,pods,endpointslice -l 'app=booking-lab'
kubectl -n apollo-airlines get endpointslice -l kubernetes.io/service-name=booking-lab

kubectl -n apollo-airlines port-forward svc/booking-lab 18083:8082 >/dev/null 2>&1 &
PF=$!; sleep 2
curl -s http://127.0.0.1:18083/readyz        # {"status":"ok"}
kill "$PF"
```

| You see | Likely cause | First command |
|---|---|---|
| `booking-lab` Pods `Running` but `0/1` | Missing or misordered DB settings, so `/readyz` returns 503 | `kubectl -n apollo-airlines logs deploy/booking-lab` (look for `password authentication failed` or `DB connection timeout`) |
| `CreateContainerConfigError` | ConfigMap or Secret name or key typo | `kubectl -n apollo-airlines events --for pod/<pod>` |
| EndpointSlice shows no endpoints | Service selector does not match the Pod labels | `kubectl -n apollo-airlines get pods --show-labels` |
| `ErrImagePull` | Image tag or `imagePullPolicy` wrong | `kubectl -n apollo-airlines describe pod <pod>` |

Try the classic mistake on purpose: put `DATABASE_URL` above `POSTGRES_PASSWORD`, apply, and read `kubectl exec deploy/booking-lab -n apollo-airlines -- printenv DATABASE_URL`. The literal text `$(POSTGRES_PASSWORD)` is still in the URL.

Clean up:

```bash
kubectl delete -f learner-work/stage1/work/
```

## Part 2: mystery faults

```bash
bash learner-work/stage1/mystery-faults.sh list
bash learner-work/stage1/mystery-faults.sh inject        # random fault; or: inject 3
bash learner-work/stage1/mystery-faults.sh symptom       # re-print the symptom
bash learner-work/stage1/mystery-faults.sh hint          # where to look
bash learner-work/stage1/mystery-faults.sh answer        # root cause and fix
bash learner-work/stage1/mystery-faults.sh verify        # is Stage 1 healthy again?
bash learner-work/stage1/mystery-faults.sh reset         # restore from stages/stage1/k8s
```

- The script only runs against `kind-apollo11` or `kind-apollo11-dev` (`--context` or `KUBE_CONTEXT` override `current-context`).
- Inject one fault at a time. `reset` replaces the Stage 1 ConfigMap, Secret and app Deployments from `stages/stage1/k8s`, re-applies the app Services, and restarts `booking`.
- Record your diagnosis with [`../EVIDENCE_TEMPLATE.md`](../EVIDENCE_TEMPLATE.md).
- The docs page **Operate → Debugging workloads** explains each rung and has collapsed answers for all six faults.
