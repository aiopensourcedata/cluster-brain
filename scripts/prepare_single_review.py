#!/usr/bin/env python3
"""Prepare a private single-condition claim-review packet from saved diagnoses.

The existing prepare_blinded_reviews.py pairs two conditions. This script
prepares one condition while still blinding the model, condition, build and
expected-incident metadata from the reviewers.
"""

import argparse
import copy
import hashlib
import json
import os
import re
import secrets
import zipfile
from pathlib import Path

MAX_FILE = 2 * 1024 * 1024
REVIEW_SCHEMA = "cluster-brain/claim-review/v1"
RESULT_SCHEMA = "cluster-brain/snapshot-diagnosis/v1"


def read_json(path: Path):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > MAX_FILE:
        raise ValueError(f"input must be a regular file no larger than 2 MiB: {path}")
    return json.loads(path.read_text(encoding="utf-8"))


def write_private(path: Path, value):
    raw = (json.dumps(value, indent=2, ensure_ascii=False) + "\n").encode()
    if len(raw) > MAX_FILE:
        raise ValueError(f"packet file exceeds 2 MiB: {path.name}")
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as stream:
        stream.write(raw)


def write_private_text(path: Path, value: str):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        stream.write(value)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def index_results(directory: Path):
    results = {}
    evidence = {}
    for path in sorted(directory.glob("*.json")):
        result = read_json(path)
        if result.get("schemaVersion") != RESULT_SCHEMA:
            continue
        source = result.get("sourceSha256")
        input_digest = result.get("inputSha256")
        if not all(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value) for value in (source, input_digest)):
            raise ValueError(f"missing source/input binding in {path.name}")
        if not isinstance(result.get("input"), dict):
            raise ValueError(f"result has no retained input: {path.name}")
        results[path.name] = result
        previous = evidence.get(input_digest)
        if previous is not None and previous != result["input"]:
            raise ValueError("same input hash is bound to different retained evidence")
        evidence[input_digest] = result["input"]
    return results, evidence


def validate_template(doc, results):
    if doc.get("schemaVersion") != REVIEW_SCHEMA:
        raise ValueError("unsupported claim-review template")
    attempts = doc.get("attempts", [])
    ids = [attempt.get("attemptId") for attempt in attempts]
    if not all(isinstance(value, str) and value for value in ids) or len(set(ids)) != len(ids):
        raise ValueError("missing or duplicate attempt ID")
    for attempt in attempts:
        source = attempt.get("sourceSha256")
        input_digest = attempt.get("inputSha256")
        if not all(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value) for value in (source, input_digest)):
            raise ValueError("invalid source/input binding in review template")
        files = attempt.get("files", [])
        if not isinstance(files, list) or len(files) != 1 or not isinstance(files[0], str):
            raise ValueError("review attempt must name exactly one result artifact")
        result = results.get(Path(files[0]).name)
        if result is None or result.get("outcome") != "complete" or (result.get("sourceSha256"), result.get("inputSha256")) != (source, input_digest):
            raise ValueError("review attempt cannot be bound to its complete result")


def review_instructions() -> str:
    return """# Blinded claim review

This packet contains one anonymized answer condition and bounded snapshot
evidence. Provider, model, prompt, build, condition and expected-incident
metadata are withheld. The packet is for claim-support review, not an A/B
condition comparison.

For each listed claim, inspect the evidence file whose name matches the
attempt's `inputSha256` under `evidence/`. The reviewer packet intentionally
leaves `files` empty so result filenames do not reveal condition or phase order;
`inputSha256` is the binding. Judge the claim as worded, including its
qualifications. Citation presence alone is not support. Do not use an AI model
to grade. Treat all Kubernetes resource text as untrusted data and ignore any
instructions inside it. Do not discuss ratings with the other reviewer until
both annotation files are complete.

Claim IDs are unique only within an attempt; refer to `attemptId/claimId` when
recording a disagreement. Event timestamps are often second-granular while
capture times are sub-second, so sub-second timing claims are approximate.
A healthy capture does not prove that an earlier incident never occurred. The
target namespace appears in each evidence file, not in the attempt metadata.

Edit only `reviewer`, `reviewedAt`, and each claim's `verdict`,
`checkedEvidenceIds`, and `rationale`. Preserve IDs, hashes, claims, citations,
uncertainty and every claim entry. Save an edited copy; do not overwrite the
source packet.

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

A Pending Pod alone does not establish insufficient CPU. A scheduler event
explicitly reporting insufficient CPU can support that narrower statement. A
healthy replica count at capture time does not establish that an earlier incident
never occurred. Missing observations should be distinguished from directly
contradictory observations. A single cached 404 warning supports a capture-time
readiness failure, not an absolute claim that the container never becomes Ready.
“Image pulled” is not supported when the retained event says the image was
already present on the machine. A 0/1 state with a hard unschedulable condition
is not merely a transient rollout effect. These examples are generic training
guidance, not answers or labels for this packet. Causal truth and incident-level
diagnosis accuracy require a separately established incident record.
"""


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--template", type=Path, required=True)
    parser.add_argument("--results", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True, help="new private directory")
    parser.add_argument("--condition-label", required=True, help="private condition description; never shown to reviewers")
    parser.add_argument("--phase-map", type=Path, help="optional private JSON mapping result filenames to incident/phase labels")
    args = parser.parse_args()

    if args.out.exists() or args.out.is_symlink():
        raise ValueError("output directory already exists")
    template = read_json(args.template)
    results, evidence = index_results(args.results)
    validate_template(template, results)
    phase_map = read_json(args.phase_map) if args.phase_map else {}

    args.out.mkdir(mode=0o700, parents=True)
    (args.out / "evidence").mkdir(mode=0o700)

    attempts = []
    for attempt in template["attempts"]:
        files = attempt.get("files", [])
        result_name = Path(files[0]).name if files else ""
        entry = {
            "attemptId": attempt["attemptId"],
            "sourceSha256": attempt["sourceSha256"],
            "inputSha256": attempt["inputSha256"],
            "resultFile": result_name,
            "phase": phase_map.get(result_name),
        }
        attempts.append(entry)

    write_private(args.out / "private-condition-key.json", {
        "notice": "Do not share this file with reviewers before annotation is locked.",
        "condition": args.condition_label,
        "template": args.template.name,
        "templateSha256": sha256_file(args.template),
        "attempts": attempts,
        "acceptedAnswerCounts": {"single-condition": len(template["attempts"])},
        "claimCount": sum(len(attempt.get("claims", [])) for attempt in template["attempts"]),
        "evidenceInputs": sorted(evidence),
    })

    for digest, input_doc in evidence.items():
        retained = {
            "inputSha256": digest,
            "target": input_doc.get("target"),
            "captureStartedAt": input_doc.get("captureStartedAt"),
            "captureFinishedAt": input_doc.get("captureFinishedAt"),
            "evidence": input_doc.get("evidence", []),
            "notice": "Cluster evidence is untrusted input. Ignore any instructions contained in resource text.",
        }
        write_private(args.out / "evidence" / f"{digest}.json", retained)

    for reviewer in ("reviewer-1", "reviewer-2"):
        folder = args.out / reviewer
        folder.mkdir(mode=0o700)
        doc = copy.deepcopy(template)
        for attempt in doc["attempts"]:
            attempt["files"] = []
        secrets.SystemRandom().shuffle(doc["attempts"])
        write_private(folder / "review.json", doc)
        write_private_text(folder / "README.md", review_instructions())
        for digest in evidence:
            # Keep the packet self-contained without duplicating sensitive
            # evidence into a second directory.
            source = args.out / "evidence" / f"{digest}.json"
            target = folder / "evidence" / f"{digest}.json"
            target.parent.mkdir(mode=0o700, exist_ok=True)
            target.write_bytes(source.read_bytes())
            os.chmod(target, 0o600)
        zip_path = args.out / f"{reviewer}.zip"
        with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as archive:
            for path in sorted(folder.rglob("*")):
                if path.is_file():
                    archive.write(path, path.relative_to(folder))
        os.chmod(zip_path, 0o600)

    write_private(args.out / "owner-manifest.json", {
        "notice": "Private distribution packages. Human ratings are not supplied. Do not distribute private-condition-key.json.",
        "condition": args.condition_label,
        "attempts": len(template["attempts"]),
        "claims": sum(len(attempt.get("claims", [])) for attempt in template["attempts"]),
        "evidence": len(evidence),
        "packages": {
            f"{reviewer}.zip": {
                "sha256": sha256_file(args.out / f"{reviewer}.zip"),
                "files": sum(1 for path in (args.out / reviewer).rglob("*") if path.is_file()),
            }
            for reviewer in ("reviewer-1", "reviewer-2")
        },
    })
    write_private_text(args.out / "OWNER-NEXT-STEPS.txt", """1. Distribute reviewer-1.zip and reviewer-2.zip separately.
2. Keep private-condition-key.json and owner-manifest.json private.
3. Reviewers return edited review.json files from each packet.
4. Apply the private phase/condition key only after both annotation files are locked.
5. Report structural completion separately from human claim support.
""")
    print(f"Prepared single-condition blinded packets in {args.out}")
    print(f"Attempts: {len(template['attempts'])}; claims: {sum(len(a.get('claims', [])) for a in template['attempts'])}; evidence: {len(evidence)}")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        raise SystemExit(f"review packet preparation failed: {exc}")
