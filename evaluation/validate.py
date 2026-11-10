#!/usr/bin/env python3
"""Validate the scenario coverage matrix without running a cluster."""

from __future__ import annotations

import json
import pathlib
import sys

MATRIX = pathlib.Path(__file__).with_name("cases") / "case-matrix.json"
REQUIRED_PHASES = {"baseline", "fault", "recovery"}
SCHEMA = "cluster-brain/case-matrix/v1"


def load(path: pathlib.Path = MATRIX) -> dict:
    return json.loads(path.read_text(encoding="utf-8"))


def validate(doc: dict) -> list[str]:
    errors: list[str] = []

    if doc.get("schemaVersion") != SCHEMA:
        errors.append(f"schemaVersion must be {SCHEMA!r}")

    if doc.get("repetitions") != 3:
        errors.append("repetitions must be 3")

    applications = doc.get("applications") or []
    faults = doc.get("faultFamilies") or []
    cases = doc.get("cases") or []

    application_ids = {item.get("id") for item in applications}
    fault_ids = {item.get("id") for item in faults}

    if len(application_ids) < 3:
        errors.append("at least three applications are required")
    if len(fault_ids) < 6:
        errors.append("at least six fault families are required")
    if len(cases) != 18:
        errors.append("exactly 18 cases are required")

    case_ids = [case.get("id") for case in cases]
    if len(case_ids) != len(set(case_ids)):
        errors.append("case IDs must be unique")

    pairs: list[tuple[object, object]] = []
    per_application = {application: 0 for application in application_ids}

    for case in cases:
        application = case.get("application")
        fault = case.get("faultFamily")
        if application not in application_ids:
            errors.append(f"case {case.get('id')!r} uses an undeclared application")
        else:
            per_application[application] += 1
        if fault not in fault_ids:
            errors.append(f"case {case.get('id')!r} uses an undeclared fault family")
        if set(case.get("phases") or []) != REQUIRED_PHASES:
            errors.append(f"case {case.get('id')!r} must define baseline, fault and recovery")
        if not case.get("expected"):
            errors.append(f"case {case.get('id')!r} has no expected outcome")
        pairs.append((application, fault))

    if len(pairs) != len(set(pairs)):
        errors.append("application/fault pairs must be unique")

    used_faults = {case.get("faultFamily") for case in cases}
    if used_faults != fault_ids:
        errors.append("every declared fault family must be used")

    for application, count in sorted(per_application.items()):
        if count < 6:
            errors.append(f"application {application!r} has only {count} cases")

    return errors


def main() -> int:
    doc = load()
    errors = validate(doc)
    if errors:
        for error in errors:
            print(f"error: {error}", file=sys.stderr)
        return 1

    applications = len(doc["applications"])
    faults = len(doc["faultFamilies"])
    cases = len(doc["cases"])
    repetitions = doc["repetitions"]
    print(
        f"Validated {cases} cases across {applications} applications and "
        f"{faults} fault families; {cases * repetitions} planned runs."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
