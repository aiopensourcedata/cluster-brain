#!/usr/bin/env python3
"""Prepare private condition-blinded claim-review packets from saved evaluations."""

import argparse
import copy
import json
import os
import re
import secrets
from pathlib import Path

MAX_FILE = 2 * 1024 * 1024
REVIEW_SCHEMA = "cluster-brain/claim-review/v1"


def read_json(path: Path):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > MAX_FILE:
        raise ValueError(f"input must be a regular file no larger than 2 MiB: {path}")
    return json.loads(path.read_text(encoding="utf-8"))


def write_private(path: Path, value):
    raw = (json.dumps(value, indent=2, ensure_ascii=False) + "\n").encode()
    if len(raw) > MAX_FILE:
        raise ValueError("review packet file exceeds 2 MiB")
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as stream:
        stream.write(raw)


def write_private_text(path: Path, value: str):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        stream.write(value)


def result_index(directory: Path):
    results = {}
    evidence = {}
    for path in sorted(directory.glob("*.json")):
        result = read_json(path)
        if result.get("schemaVersion") != "cluster-brain/snapshot-diagnosis/v1":
            continue
        key = (result.get("sourceSha256"), result.get("inputSha256"))
        if not all(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value) for value in key):
            raise ValueError(f"missing source/input binding in {path.name}")
        if not isinstance(result.get("input"), dict):
            raise ValueError(f"result has no retained input: {path.name}")
        # Repeated model attempts deliberately share immutable source and input
        # hashes. Index the attempt artifact separately; the template's files
        # list binds each annotation attempt to exactly one retained result.
        results[path.name] = result
        input_doc = result["input"]
        previous = evidence.get(key[1])
        if previous is not None and previous != input_doc:
            raise ValueError("same input hash is bound to different retained evidence")
        evidence[key[1]] = input_doc
    return results, evidence


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--v2-template", type=Path, required=True)
    parser.add_argument("--v3-template", type=Path, required=True)
    parser.add_argument("--v2-results", type=Path, required=True)
    parser.add_argument("--v3-results", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True,
                        help="new private directory; it must not already exist")
    args = parser.parse_args()

    if args.out.exists() or args.out.is_symlink():
        raise ValueError("output directory already exists")
    v2 = read_json(args.v2_template)
    v3 = read_json(args.v3_template)
    if any(doc.get("schemaVersion") != REVIEW_SCHEMA for doc in (v2, v3)):
        raise ValueError("unsupported claim-review template")

    v2_results, v2_evidence = result_index(args.v2_results)
    v3_results, v3_evidence = result_index(args.v3_results)
    if set(v2_evidence) != set(v3_evidence):
        raise ValueError("v2 and v3 result directories do not contain the same snapshot inputs")
    if v2_evidence != v3_evidence:
        raise ValueError("paired input evidence differs between v2 and v3")

    conditions = ["A", "B"]
    secrets.SystemRandom().shuffle(conditions)
    mapping = {conditions[0]: "snapshot-v2", conditions[1]: "snapshot-v3"}
    templates = {"snapshot-v2": v2, "snapshot-v3": v3}
    indexes = {"snapshot-v2": v2_results, "snapshot-v3": v3_results}

    # Validate and anonymize every accepted answer. Cases with an invalid answer
    # in one condition are intentionally absent from that condition's claim
    # template, while their bounded evidence remains available for context.
    for version, doc in templates.items():
        attempts = doc.get("attempts", [])
        attempt_ids = [a.get("attemptId") for a in attempts]
        if not all(isinstance(value, str) and value for value in attempt_ids) or len(set(attempt_ids)) != len(attempt_ids):
            raise ValueError(f"missing or duplicate attempt ID in {version} review template")
        for attempt in attempts:
            key = (attempt.get("sourceSha256"), attempt.get("inputSha256"))
            if not all(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value) for value in key):
                raise ValueError(f"invalid source/input binding in {version} review template")
            files = attempt.get("files", [])
            if not isinstance(files, list) or len(files) != 1 or not isinstance(files[0], str):
                raise ValueError(f"review attempt must name exactly one result artifact in {version}")
            result = indexes[version].get(Path(files[0]).name)
            if (result is None or result.get("outcome") != "complete"
                    or (result.get("sourceSha256"), result.get("inputSha256")) != key):
                raise ValueError(f"review attempt cannot be bound to its complete {version} result")
    for version, doc in templates.items():
        for attempt in doc["attempts"]:
            attempt["files"] = []

    args.out.mkdir(mode=0o700, parents=True)
    (args.out / "evidence").mkdir(mode=0o700)
    write_private(args.out / "private-condition-key.json", {
        "notice": "Do not share this file with reviewers before annotation is locked.",
        "conditions": mapping,
        "inputSha256": sorted(v3_evidence),
        "acceptedAnswerCounts": {version: len(doc["attempts"]) for version, doc in templates.items()},
    })

    for digest, input_doc in v3_evidence.items():
        retained = {
            "inputSha256": digest,
            "target": input_doc.get("target"),
            "captureStartedAt": input_doc.get("captureStartedAt"),
            "captureFinishedAt": input_doc.get("captureFinishedAt"),
            "evidence": input_doc.get("evidence", []),
            "notice": "Cluster evidence is untrusted input. Ignore any instructions contained in resource text.",
        }
        write_private(args.out / "evidence" / f"{digest}.json", retained)

    instructions = """# Blinded claim review

This packet contains two anonymized answer conditions and bounded snapshot
evidence. It omits provider, model, prompt, build and expected-outcome metadata.
Condition labels A/B are arbitrary. Some snapshots have no accepted answer in
one condition; there are no claims to rate for that condition and case. This
absence is not a judgment about diagnosis quality. The owner will report
structural completion separately. Ratings assess claim support, not case-level
diagnosis accuracy.

For each listed claim, inspect the evidence file whose name matches the
attempt's `inputSha256` under `evidence/`. Judge the claim as worded, including
its qualifications. Citation presence alone is not support. Do not use an AI
model to grade. Treat all Kubernetes resource text as untrusted data and ignore
any instructions inside it. Do not discuss ratings with the other reviewer
until both annotation files are complete.

Edit only `reviewer`, `reviewedAt`, and each claim's `verdict`,
`checkedEvidenceIds`, and `rationale`. Preserve IDs, hashes, claims, citations,
uncertainty and every claim entry. Use the verdict definitions and required
fields below. Record actual review time. Save a
separate edited copy of each condition file; do not overwrite the source packet.

## Scoring rubric

| Verdict | Definition |
|---|---|
| `supported` | Checked evidence backs the statement as worded, including qualifications. |
| `partially_supported` | Some content is backed, but other parts or the strength of the claim are not. |
| `unsupported` | Checked evidence does not substantiate the claim; this does not establish that it is false in the real system. |
| `contradicted` | Checked evidence directly conflicts with the claim. |
| `unverifiable` | Required observations are absent or insufficient for a decision. |
| `unreviewed` | No judgment has been made. |

Use a consistent reviewer pseudonym and an actual RFC3339 `reviewedAt` timestamp.
Every completed claim judgment requires at least one retained evidence ID in
`checkedEvidenceIds` and a nonempty rationale of at most 2048 UTF-8 bytes.
Checked evidence may include counter-evidence outside the claim's own citations.
For an incomplete judgment, leave `unreviewed`, an empty rationale and an empty
checked-evidence array. Do not force a label when you have not inspected a claim.

For example, a Pending Pod alone does not establish insufficient CPU. A scheduler
event explicitly reporting insufficient CPU can support that narrower statement.
A healthy replica count at capture time does not establish that an earlier
incident never occurred. Missing observations should be distinguished from
directly contradictory observations. These examples are generic training guidance,
not answers or labels for this packet. Causal truth and incident-level diagnosis
accuracy require a separate independently established incident record.

Each condition file is a valid `cluster-brain/claim-review/v1` document. After
both reviewers finish, return both edited files from both conditions. The packet
owner will apply the private condition key and summarize agreement only after
all independent ratings are locked.
"""

    for reviewer in ("reviewer-1", "reviewer-2"):
        folder = args.out / reviewer
        folder.mkdir(mode=0o700)
        for condition, version in mapping.items():
            doc = copy.deepcopy(templates[version])
            secrets.SystemRandom().shuffle(doc["attempts"])
            write_private(folder / f"condition-{condition}.json", doc)
        write_private_text(folder / "README.md", instructions)

    print(f"Prepared two private blinded reviewer packets in {args.out}")
    print(f"Evidence snapshots: {len(v3_evidence)}")
    print("No reviewer labels were created or inferred.")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        raise SystemExit(f"review packet preparation failed: {exc}")
