"""Real Kubernetes + real Ollama integration. No mocked production API data.

Run against a local backend configured with an explicit disposable kubeconfig.
The selected model must already be installed; no model downloads are requested.
"""
import json
import os
import pathlib
import urllib.error
import urllib.request

base = os.environ.get("CB_TEST_URL", "http://127.0.0.1:18081")
token = pathlib.Path(os.environ["CB_TEST_TOKEN_FILE"]).read_text().strip()
namespace = os.environ.get("CB_TEST_NAMESPACE", "cluster-brain")


def request(path, data=None, method=None, expected=200):
    payload = json.dumps(data).encode() if data is not None else None
    headers = {"Authorization": "Bearer " + token}
    if payload is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + "/api/v1/" + path, data=payload,
                                 headers=headers, method=method)
    try:
        response = urllib.request.urlopen(req, timeout=135)
        assert response.status == expected
        return response
    except urllib.error.HTTPError as error:
        assert error.code == expected, (path, error.code)
        return error


config = json.load(request("ai/config"))
assert not config["enabled"]
pods = json.load(request("resources?kind=Pod&namespace=" + namespace))["items"]
pod = next(p for p in pods if p["name"].startswith("evidence-test-"))
target = {"kind": "Pod", "namespace": namespace, "name": pod["name"]}
container = pod["containers"][0]["name"]
logs = json.load(request("logs?namespace=" + namespace + "&name=" + pod["name"]
                         + "&container=" + container + "&lines=100"))
assert "TEST-SENSITIVE-SENTINEL" not in json.dumps(logs)
assert len(logs["text"].encode()) <= 33000

cfg = {"enabled": True, "provider": "ollama",
       "endpoint": os.environ.get("CB_TEST_OLLAMA", "http://127.0.0.1:11434"),
       "model": os.environ.get("CB_TEST_MODEL", "gemma3:1b")}
saved = json.load(request("ai/config", cfg, "PUT"))
assert saved["enabled"]
models = json.load(request("ai/models"))["items"]
assert cfg["model"] in models

prompt = {"question": "Describe this Pod's observed status. Cite the evidence IDs. "
          "Do not guess a root cause or claim to execute actions.",
          "target": target, "shareContext": False, "includeLogs": False}
assert request("ai/chat", prompt, "POST", expected=400).code == 400
prompt["shareContext"] = True
evidence, answer, done, errors, observations = [], "", False, [], []
with request("ai/chat", prompt, "POST") as response:
    event = ""
    for raw in response:
        line = raw.decode().rstrip("\r\n")
        if line.startswith("event: "):
            event = line[7:]
        elif line.startswith("data: "):
            data = json.loads(line[6:])
            if event == "progress":
                print("Investigation progress:", data["message"], flush=True)
            if event == "evidence":
                evidence.append(data)
            elif event == "observation":
                observations.append(data)
            elif event == "token":
                answer += data["text"]
            elif event == "done":
                done = True
            elif event == "error":
                errors.append(data["message"])
assert done and not errors, errors
assert evidence and answer
assert observations and all(o["evidenceId"] in {e["id"] for e in evidence} for o in observations)
assert any(e["tool"] == "resource_status" for e in evidence)
assert all(e["tool"] != "logs" for e in evidence), "logs shared without consent"
assert all(e["target"] == target for e in evidence)
serialized = json.dumps({"evidence": evidence, "answer": answer})
assert "TEST-SENSITIVE-SENTINEL" not in serialized
assert token not in serialized
cfg["enabled"] = False
json.load(request("ai/config", cfg, "PUT"))
print("Real Kubernetes + Ollama: model discovery, consent, bounded logs, tool evidence, SSE completion and redaction passed")
print("Evidence tools:", ", ".join(e["tool"] for e in evidence))
