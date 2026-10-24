"""Verify opt-in logs on a real Helm-installed backend using its service account."""
import json
import os
import pathlib
import urllib.error
import urllib.parse
import urllib.request

base = os.environ.get("CB_TEST_URL", "http://127.0.0.1:18080")
token = pathlib.Path(os.environ["CB_TEST_TOKEN_FILE"]).read_text().strip()
namespace = os.environ.get("CB_TEST_NAMESPACE", "cluster-brain")


def get(path, expected=200):
    request = urllib.request.Request(base + "/api/v1/" + path,
                                     headers={"Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            assert response.status == expected
            return json.load(response)
    except urllib.error.HTTPError as error:
        assert error.code == expected, (path, error.code)
        return json.load(error)


assert get("status")["logsEnabled"]
pods = get("resources?kind=Pod&namespace=" + namespace)["items"]
pod = next(p for p in pods if p["name"].startswith("evidence-test-"))
query = {"namespace": namespace, "name": pod["name"],
         "container": pod["containers"][0]["name"], "lines": "100"}
result = get("logs?" + urllib.parse.urlencode(query))
assert len(result["text"].encode()) <= 33000
assert "TEST-SENSITIVE-SENTINEL" not in result["text"]
assert token not in result["text"]
query["lines"] = "501"
assert get("logs?" + urllib.parse.urlencode(query), 400)["error"]
query["lines"], query["container"] = "100", "not-a-container"
assert get("logs?" + urllib.parse.urlencode(query), 400)["error"]
print("Helm-installed Pod log API: service-account access, bounds, declared-container validation and sanitized output passed")
