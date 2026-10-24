"""Exercise a real installed API. No credentials are printed or persisted."""
import json
import os
import pathlib
import urllib.error
import urllib.request

base = os.environ.get("CB_TEST_URL", "http://127.0.0.1:18080")
token = pathlib.Path(os.environ["CB_TEST_TOKEN_FILE"]).read_text().strip()
namespace = os.environ.get("CB_TEST_NAMESPACE", "cluster-brain")


def fetch(path, authenticated=True, expected=200):
    headers = {"Authorization": "Bearer " + token} if authenticated else {}
    request = urllib.request.Request(base + path, headers=headers)
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            assert response.status == expected
            raw = response.read().decode()
    except urllib.error.HTTPError as error:
        assert error.code == expected, (path, error.code, expected)
        raw = error.read().decode()
    assert "TEST-SENSITIVE-SENTINEL" not in raw
    assert token not in raw
    return json.loads(raw)


fetch("/api/v1/resources", authenticated=False, expected=401)
fetch("/readyz")
status = fetch("/api/v1/status")
assert status["synced"] and not status["ai"]["enabled"]
overview = fetch("/api/v1/overview")
assert overview["counts"]["Node"] >= 1
assert overview["counts"]["Namespace"] >= 1
pods = fetch("/api/v1/resources?kind=Pod&limit=1")
assert pods["total"] >= 1 and len(pods["items"]) == 1
fetch("/api/v1/resources?kind=Secret", expected=400)
detail = fetch("/api/v1/resource?kind=Deployment&namespace=" + namespace + "&name=evidence-test")
assert detail["resource"]["name"] == "evidence-test"
fetch("/api/v1/events?namespace=" + namespace)
graph = fetch("/api/v1/topology?namespace=" + namespace)
evidence = {edge["evidence"] for edge in graph["edges"]}
assert "metadata.ownerReferences.uid" in evidence
assert "spec.selector matches metadata.labels" in evidence
assert "Ingress backend.service" in evidence
assert "spec reference (existence unverified)" in evidence
assert any(value.startswith("EndpointSlice targetRef.uid:") for value in evidence)
print("Installed API: real inventory, details, events, topology, redaction, authentication and AI-disabled checks passed")
