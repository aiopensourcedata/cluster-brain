"""Validate the Q1 scenario coverage matrix without running a cluster."""

import json
import pathlib
import unittest

MATRIX = pathlib.Path(__file__).with_name("scenarios") / "q1-case-matrix.json"
REQUIRED_PHASES = {"baseline", "fault", "recovery"}


class Q1CaseMatrixTest(unittest.TestCase):
    def setUp(self):
        self.doc = json.loads(MATRIX.read_text(encoding="utf-8"))

    def test_schema_and_required_coverage(self):
        self.assertEqual(self.doc["schemaVersion"], "cluster-brain/q1-case-matrix/v1")
        applications = {item["id"] for item in self.doc["applications"]}
        faults = {item["id"] for item in self.doc["faultFamilies"]}
        cases = self.doc["cases"]
        self.assertGreaterEqual(len(applications), 3)
        self.assertGreaterEqual(len(faults), 6)
        self.assertEqual(len(cases), 18)
        self.assertEqual(len({case["id"] for case in cases}), len(cases))

    def test_each_application_has_six_cases_and_three_phases(self):
        applications = {item["id"] for item in self.doc["applications"]}
        by_application = {application: 0 for application in applications}
        for case in self.doc["cases"]:
            self.assertIn(case["application"], applications)
            self.assertEqual(set(case["phases"]), REQUIRED_PHASES)
            self.assertTrue(case.get("expected"))
            by_application[case["application"]] += 1
        self.assertTrue(all(count >= 6 for count in by_application.values()), by_application)

    def test_no_duplicate_application_fault_pair(self):
        pairs = [(case["application"], case["faultFamily"]) for case in self.doc["cases"]]
        self.assertEqual(len(pairs), len(set(pairs)))

    def test_every_fault_family_is_used(self):
        used = {case["faultFamily"] for case in self.doc["cases"]}
        declared = {item["id"] for item in self.doc["faultFamilies"]}
        self.assertEqual(used, declared)


if __name__ == "__main__":
    unittest.main()
