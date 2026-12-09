#!/usr/bin/env bash
# Stage 1 hidden-fault drill: inject one unannounced fault into the running
# Stage 1 airline (namespace apollo-airlines), diagnose it with the evidence
# ladder, fix it, then verify. Every fault changes live objects only; `reset`
# restores them from stages/stage1/k8s.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
K8S_DIR="${REPO_ROOT}/stages/stage1/k8s"
STATE_DIR="${SCRIPT_DIR}/work"
STATE_FILE="${STATE_DIR}/.mystery-fault"
NS="apollo-airlines"
APPS=(identity flight booking search notification frontend)
INFRA=(identity-db flight-db booking-db redis)
FAULT_COUNT=6

CONTEXT="${KUBE_CONTEXT:-}"
ACTION=""
FAULT=""

usage() {
  cat <<EOF
Usage: $0 <command> [--context kind-apollo11|kind-apollo11-dev]

Commands:
  list            Show fault numbers (no cluster access, no spoilers)
  inject [N]      Inject fault N (1-${FAULT_COUNT}); random if N is omitted
  symptom         Re-print the symptom of the injected fault
  hint            Print a hint for the injected fault (where to look)
  answer          Print the root cause and the fix
  verify          Check that Stage 1 is healthy again
  reset           Restore Stage 1 objects from stages/stage1/k8s and forget the fault

Requires Stage 1 to be running (bash stages/stage1/scripts/apply.sh).
Inject one fault at a time. Run 'reset' before injecting another.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --context)
      [[ $# -ge 2 ]] || { echo "--context requires a value" >&2; exit 2; }
      CONTEXT="$2"
      shift 2
      ;;
    list|symptom|hint|answer|verify|reset)
      ACTION="$1"
      shift
      ;;
    inject)
      ACTION="inject"
      shift
      if [[ $# -gt 0 && "$1" =~ ^[0-9]+$ ]]; then
        FAULT="$1"
        shift
      fi
      ;;
    *)
      echo "Unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

[[ -n "${ACTION}" ]] || { usage >&2; exit 2; }

if [[ "${ACTION}" == "list" ]]; then
  echo "Stage 1 mystery faults: 1 2 3 4 5 6 (run: $0 inject [N])"
  echo "Each one breaks a different link: probes, dependencies, config keys, Service wiring, credentials or images."
  exit 0
fi

require_state() {
  [[ -f "${STATE_FILE}" ]] || { echo "No fault injected yet. Run: $0 inject" >&2; exit 1; }
}

saved_fault() {
  cat "${STATE_FILE}"
}

symptom_text() {
  case "$1" in
    1) echo "One search Pod keeps restarting and 'kubectl rollout status deploy/search' never finishes." ;;
    2) echo "booking and search Pods show Running but 0/1 READY. The frontend cannot list flights or book." ;;
    3) echo "A routine change to notification never finishes rolling out. Old notification Pods still serve." ;;
    4) echo "booking Pods are 2/2 Running and Ready, but requests through Service/booking fail." ;;
    5) echo "A routine 'kubectl rollout restart deploy/booking' never finishes. The new booking Pod stays 0/1." ;;
    6) echo "A frontend update never finishes rolling out. The new frontend Pod never starts its container." ;;
    *) echo "Unknown fault $1" >&2; exit 2 ;;
  esac
}

hint_text() {
  case "$1" in
    1) echo "Rung 2 (events) for the restarting Pod: which probe fails, and on which port? Then compare with rung 4 (logs --previous): which port did the process say it listens on?" ;;
    2) echo "Rung 3: describe a 0/1 booking Pod and read the probe failure. Port-forward to that Pod (not the Service) and curl /readyz: the JSON names the dependency. Then look at that dependency's Deployment." ;;
    3) echo "Rung 1 shows the new Pod's STATUS column. It is not a crash. Rung 2 events say exactly which object and key are missing." ;;
    4) echo "Pods are fine, so climb the Service side: compare 'kubectl describe svc booking' (TargetPort) with the container port in the Deployment and the EndpointSlice port." ;;
    5) echo "Rung 4: logs of the new booking Pod. The app retries something at start-up. Which value does it read, and where does that value come from?" ;;
    6) echo "Rung 1 STATUS plus rung 2 events from the kubelet. Then check which image tags exist inside the kind nodes (docker exec <node> crictl images)." ;;
    *) echo "Unknown fault $1" >&2; exit 2 ;;
  esac
}

answer_text() {
  case "$1" in
    1) cat <<'EOF'
Root cause: Deployment/search has env PORT=9090 (it normally comes from ConfigMap key PORT_SEARCH=8083).
search listens on :9090, so the livenessProbe on :8083/healthz gets "connection refused" and the kubelet
kills the container until it reaches CrashLoopBackOff. maxUnavailable rounds to 0, so the old Pods keep serving.
Evidence: kubectl events --for pod/<new-search-pod>  ->  Liveness probe failed: ... connect: connection refused
          kubectl logs <new-search-pod> --previous   ->  Listening and serving HTTP on :9090
Fix:      kubectl -n apollo-airlines rollout undo deploy/search
     (or) kubectl replace --save-config -f stages/stage1/k8s/apps/search/search-dep.yaml
EOF
      ;;
    2) cat <<'EOF'
Root cause: Deployment/flight was scaled to 0. booking's and search's /readyz call flight's /readyz,
so they return 503 and their readiness probes fail. Service/flight has no endpoints.
Evidence: kubectl get deploy flight -n apollo-airlines           ->  READY 0/0
          kubectl get endpointslice -l kubernetes.io/service-name=flight -n apollo-airlines  ->  <unset>
          curl /readyz via port-forward pod/<booking-pod>          ->  {"detail":"flight readiness request failed: ..."}
Fix:      kubectl -n apollo-airlines scale deploy/flight --replicas=2
EOF
      ;;
    3) cat <<'EOF'
Root cause: Deployment/notification gained env NOTIFY_URL from ConfigMap apollo-airlines-config key
NOTIFY_URL, which does not exist. The kubelet refuses to create the container: CreateContainerConfigError.
There are no logs, because the container never started.
Evidence: kubectl events --for pod/<new-notification-pod>  ->  Error: couldn't find key NOTIFY_URL in ConfigMap ...
Fix:      kubectl -n apollo-airlines rollout undo deploy/notification
     (or) kubectl replace --save-config -f stages/stage1/k8s/apps/notification/notification-dep.yaml
EOF
      ;;
    4) cat <<'EOF'
Root cause: Service/booking targetPort was changed from 8082 to 8081. Endpoints exist and are ready,
but traffic is sent to a port nothing listens on.
Evidence: kubectl describe svc booking -n apollo-airlines  ->  TargetPort: 8081/TCP
          kubectl get deploy booking -o jsonpath='{.spec.template.spec.containers[0].ports}'  ->  8082
Fix:      kubectl apply -f stages/stage1/k8s/apps/booking/booking-svc.yaml
EOF
      ;;
    5) cat <<'EOF'
Root cause: Secret apollo-airlines-secrets key POSTGRES_PASSWORD was changed, then booking was restarted.
booking-db still uses the old password (Postgres read it once at initdb), so the new booking Pod cannot log in
and /readyz returns 503. The old Pods still work because they read the old value at start-up.
Evidence: kubectl logs <new-booking-pod>  ->  DB not ready (will retry): pq: password authentication failed
          kubectl get secret apollo-airlines-secrets -o jsonpath='{.data.POSTGRES_PASSWORD}' | base64 -d
Fix:      kubectl replace -f stages/stage1/k8s/config/secrets.yaml
          kubectl -n apollo-airlines rollout restart deploy/booking
Note:     rollout undo alone does not help: the Secret is still wrong.
EOF
      ;;
    6) cat <<'EOF'
Root cause: Deployment/frontend image was set to apollo11/frontend:dev. That tag was never built or
loaded into the kind nodes, so the kubelet tries Docker Hub and fails: ErrImagePull, then ImagePullBackOff.
Evidence: kubectl events --for pod/<new-frontend-pod>  ->  Failed to pull image "apollo11/frontend:dev"
          docker exec apollo11-worker crictl images | grep frontend  ->  only latest
Fix:      kubectl -n apollo-airlines rollout undo deploy/frontend
     (or) docker tag apollo11/frontend:latest apollo11/frontend:dev &&
          kind load docker-image apollo11/frontend:dev --name apollo11
EOF
      ;;
    *) echo "Unknown fault $1" >&2; exit 2 ;;
  esac
}

case "${ACTION}" in
  symptom|hint|answer) require_state ;;
esac

case "${ACTION}" in
  symptom) symptom_text "$(saved_fault)"; exit 0 ;;
  hint) hint_text "$(saved_fault)"; exit 0 ;;
  answer) answer_text "$(saved_fault)"; exit 0 ;;
esac

CONTEXT="${CONTEXT:-$(kubectl config current-context 2>/dev/null || true)}"
case "${CONTEXT}" in
  kind-apollo11|kind-apollo11-dev) ;;
  *)
    echo "Refusing context '${CONTEXT:-<none>}'; this drill only targets kind-apollo11 or kind-apollo11-dev." >&2
    exit 2
    ;;
esac

kube() {
  kubectl --context "${CONTEXT}" "$@"
}

require_stage1() {
  if ! kube get deployment booking -n "${NS}" >/dev/null 2>&1; then
    echo "Stage 1 is not running in ${NS}. Run: bash stages/stage1/scripts/apply.sh" >&2
    exit 1
  fi
}

inject() {
  local n="$1"
  case "${n}" in
    1)
      kube patch deployment search -n "${NS}" --type=json -p '[
        {"op":"test","path":"/spec/template/spec/containers/0/env/1/name","value":"PORT"},
        {"op":"replace","path":"/spec/template/spec/containers/0/env/1","value":{"name":"PORT","value":"9090"}}
      ]' >/dev/null
      ;;
    2)
      kube scale deployment flight -n "${NS}" --replicas=0 >/dev/null
      ;;
    3)
      kube patch deployment notification -n "${NS}" --type=json -p '[
        {"op":"add","path":"/spec/template/spec/containers/0/env/-","value":
          {"name":"NOTIFY_URL","valueFrom":{"configMapKeyRef":{"name":"apollo-airlines-config","key":"NOTIFY_URL"}}}}
      ]' >/dev/null
      ;;
    4)
      kube patch service booking -n "${NS}" --type=json -p '[
        {"op":"test","path":"/spec/ports/0/port","value":8082},
        {"op":"replace","path":"/spec/ports/0/targetPort","value":8081}
      ]' >/dev/null
      ;;
    5)
      kube patch secret apollo-airlines-secrets -n "${NS}" --type=merge \
        -p '{"stringData":{"POSTGRES_PASSWORD":"rotated-but-db-not-told"}}' >/dev/null
      kube rollout restart deployment booking -n "${NS}" >/dev/null
      ;;
    6)
      kube set image deployment/frontend -n "${NS}" frontend=apollo11/frontend:dev >/dev/null
      ;;
    *)
      echo "Fault must be 1-${FAULT_COUNT}." >&2
      exit 2
      ;;
  esac
}

do_inject() {
  require_stage1
  if [[ -f "${STATE_FILE}" ]]; then
    echo "Fault already injected. Run '$0 reset' first." >&2
    exit 1
  fi
  if [[ -z "${FAULT}" ]]; then
    FAULT=$(( (RANDOM % FAULT_COUNT) + 1 ))
  fi
  inject "${FAULT}"
  mkdir -p "${STATE_DIR}"
  printf '%s\n' "${FAULT}" >"${STATE_FILE}"
  cat <<EOF

=== Stage 1 mystery fault injected on ${CONTEXT} (namespace ${NS}) ===
Symptom: $(symptom_text "${FAULT}")

Give it about a minute, then climb the evidence ladder and stop at the first rung that explains it:
  1. Snapshot : kubectl get deploy,rs,pods,svc -n ${NS} -o wide
  2. Events   : kubectl events -n ${NS} --types=Warning   (or: kubectl events --for pod/<pod> -n ${NS})
  3. Detail   : kubectl describe pod/<pod> -n ${NS}   (or svc/<name>, deploy/<name>)
  4. Logs     : kubectl logs <pod> -n ${NS} [--previous]
  5. Behaviour: kubectl port-forward -n ${NS} svc/booking 18082:8082  then  curl -s localhost:18082/readyz

Stuck? $0 hint   ·  Give up? $0 answer
Fixed it? $0 verify   ·  Start over: $0 reset
EOF
}

wait_rollouts() {
  local d
  for d in "${INFRA[@]}" "${APPS[@]}"; do
    kube rollout status "deployment/${d}" -n "${NS}" --timeout=180s
  done
}

do_reset() {
  require_stage1
  echo "=== Restoring Stage 1 objects on ${CONTEXT} ==="
  kube replace --save-config -f "${K8S_DIR}/config/configmap.yaml" >/dev/null
  kube replace --save-config -f "${K8S_DIR}/config/secrets.yaml" >/dev/null
  local app
  for app in "${APPS[@]}"; do
    kube replace --save-config -f "${K8S_DIR}/apps/${app}/${app}-dep.yaml" >/dev/null
    kube apply -f "${K8S_DIR}/apps/${app}/${app}-svc.yaml" >/dev/null
  done
  # booking may hold a password from an injected Secret change; restart it to re-read the Secret.
  kube rollout restart deployment booking -n "${NS}" >/dev/null
  wait_rollouts
  rm -f "${STATE_FILE}"
  echo "Stage 1 restored. Inject another fault with: $0 inject"
}

do_verify() {
  require_stage1
  local failures=0 d desired ready updated target code pf_pid
  for d in "${INFRA[@]}" "${APPS[@]}"; do
    desired="$(kube get deploy "${d}" -n "${NS}" -o jsonpath='{.spec.replicas}')"
    ready="$(kube get deploy "${d}" -n "${NS}" -o jsonpath='{.status.readyReplicas}')"
    updated="$(kube get deploy "${d}" -n "${NS}" -o jsonpath='{.status.updatedReplicas}')"
    if [[ "${desired}" -ge 1 && "${ready:-0}" == "${desired}" && "${updated:-0}" == "${desired}" ]]; then
      echo "[PASS] deploy/${d} ${ready}/${desired} ready and updated"
    else
      echo "[FAIL] deploy/${d} desired=${desired} ready=${ready:-0} updated=${updated:-0}" >&2
      failures=$((failures + 1))
    fi
  done

  target="$(kube get svc booking -n "${NS}" -o jsonpath='{.spec.ports[0].targetPort}')"
  if [[ "${target}" == "8082" ]]; then
    echo "[PASS] svc/booking targetPort 8082"
  else
    echo "[FAIL] svc/booking targetPort ${target}" >&2
    failures=$((failures + 1))
  fi

  kube port-forward -n "${NS}" svc/booking 18182:8082 >/dev/null 2>&1 &
  pf_pid=$!
  sleep 3
  code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 http://127.0.0.1:18182/readyz || true)"
  kill "${pf_pid}" >/dev/null 2>&1 || true
  wait "${pf_pid}" 2>/dev/null || true
  if [[ "${code}" == "200" ]]; then
    echo "[PASS] booking /readyz through Service returns 200 (DB, identity, flight, notification all reachable)"
  else
    echo "[FAIL] booking /readyz through Service returned ${code:-none}" >&2
    failures=$((failures + 1))
  fi

  if [[ "${failures}" -gt 0 ]]; then
    echo "Not recovered yet: ${failures} check(s) failed." >&2
    exit 1
  fi
  echo "Recovered: Stage 1 is healthy."
  if [[ -f "${STATE_FILE}" ]]; then
    echo "Run '$0 answer' to compare your diagnosis, then '$0 reset' before the next fault."
  fi
}

case "${ACTION}" in
  inject) do_inject ;;
  reset) do_reset ;;
  verify) do_verify ;;
esac
