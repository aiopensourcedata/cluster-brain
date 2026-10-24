#!/usr/bin/env bash
set -euo pipefail
: "${KUBECONFIG:?Select a disposable kubeconfig explicitly}"
: "${CB_TEST_TOKEN_FILE:?Path to the installation operator token file}"
CB_TEST_NAMESPACE="${CB_TEST_NAMESPACE:-cluster-brain}"
export CB_TEST_NAMESPACE
CB_TEST_RELEASE="${CB_TEST_RELEASE:-cluster-brain}"
CB_TEST_ACTOR="system:serviceaccount:${CB_TEST_NAMESPACE}:${CB_TEST_RELEASE}"

kubectl -n "$CB_TEST_NAMESPACE" rollout status deployment/"$CB_TEST_RELEASE" --timeout=120s
kubectl -n "$CB_TEST_NAMESPACE" apply -f tests/fixtures/workload.yaml
kubectl -n "$CB_TEST_NAMESPACE" rollout status deployment/evidence-test --timeout=120s

test "$(kubectl auth can-i list pods --all-namespaces --as="$CB_TEST_ACTOR")" = yes
check_denied() {
  answer=$(kubectl auth can-i "$@" -n "$CB_TEST_NAMESPACE" --as="$CB_TEST_ACTOR" || true)
  test "$answer" = no
}
check_denied get secrets
check_denied get pods --subresource=log
check_denied create pods --subresource=exec
check_denied delete pods
check_denied patch deployments.apps
kubectl -n "$CB_TEST_NAMESPACE" get pods --as="$CB_TEST_ACTOR" -o name
if kubectl -n "$CB_TEST_NAMESPACE" get secret "$CB_TEST_RELEASE-auth" --as="$CB_TEST_ACTOR" >/tmp/cluster-brain-forbidden.log 2>&1; then
  echo 'FAIL: service account unexpectedly read a Secret' >&2
  exit 1
fi
if ! grep -q 'Forbidden' /tmp/cluster-brain-forbidden.log; then
  echo 'FAIL: Secret access failed for a reason other than authorization' >&2
  exit 1
fi
if kubectl -n "$CB_TEST_NAMESPACE" logs deployment/"$CB_TEST_RELEASE" --as="$CB_TEST_ACTOR" >/tmp/cluster-brain-forbidden.log 2>&1; then
  echo 'FAIL: service account unexpectedly read Pod logs' >&2
  exit 1
fi
if ! grep -q 'Forbidden' /tmp/cluster-brain-forbidden.log; then
  echo 'FAIL: Pod log access failed for a reason other than authorization' >&2
  exit 1
fi

kubectl -n "$CB_TEST_NAMESPACE" port-forward service/"$CB_TEST_RELEASE" 18080:80 >/tmp/cluster-brain-port-forward.log 2>&1 &
CB_TEST_FORWARD_PID=$!
trap 'kill "$CB_TEST_FORWARD_PID" 2>/dev/null || true' EXIT
for attempt in $(seq 1 30); do
  if ! kill -0 "$CB_TEST_FORWARD_PID" 2>/dev/null; then
    cat /tmp/cluster-brain-port-forward.log >&2
    exit 1
  fi
  if curl --silent --fail http://127.0.0.1:18080/healthz >/dev/null; then break; fi
  sleep 1
done
python3 tests/api_smoke.py
echo 'Read-only RBAC checks passed'
