"""Tests for the scenario coverage matrix."""

from __future__ import annotations

import pathlib
import sys
import unittest

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import validate as matrix  # noqa: E402


class CaseMatrixTest(unittest.TestCase):
    def setUp(self) -> None:
        self.doc = matrix.load()

    def test_schema_and_required_coverage(self) -> None:
        errors = matrix.validate(self.doc)
        self.assertEqual(errors, [])

    def test_each_application_has_six_cases_and_three_phases(self) -> None:
        applications = {item["id"] for item in self.doc["applications"]}
        counts = {application: 0 for application in applications}
        for case in self.doc["cases"]:
            self.assertIn(case["application"], applications)
            self.assertEqual(set(case["phases"]), {"baseline", "fault", "recovery"})
            self.assertTrue(case.get("expected"))
            counts[case["application"]] += 1
        self.assertEqual(set(counts.values()), {6})

    def test_no_duplicate_application_fault_pair(self) -> None:
        pairs = [(case["application"], case["faultFamily"]) for case in self.doc["cases"]]
        self.assertEqual(len(pairs), len(set(pairs)))

    def test_every_fault_family_is_used(self) -> None:
        used = {case["faultFamily"] for case in self.doc["cases"]}
        declared = {item["id"] for item in self.doc["faultFamilies"]}
        self.assertEqual(used, declared)


if __name__ == "__main__":
    unittest.main()
