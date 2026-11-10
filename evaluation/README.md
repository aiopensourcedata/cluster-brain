# Evaluation cases and review tooling

This directory contains the reproducible evaluation material that is shared with
artifact reviewers. Product tests stay under `tests/`; evaluation cases and
reviewer tooling stay here.

## Layout

```text
evaluation/
├── cases/
│   └── case-matrix.json       # 3 applications × 6 faults = 18 cases
├── review/
│   ├── prepare_blinded_reviews.py
│   └── prepare_single_review.py
├── validate.py                # standalone matrix validator
└── test_case_matrix.py        # validator regression tests
```

## Validate the case matrix

The matrix is data-only and needs no cluster:

```sh
python3 evaluation/validate.py
python3 -m unittest evaluation/test_case_matrix.py
```

The validator checks the schema, required applications and fault families, the
18 unique application/fault cases, the three phases per case, and the
three-repetition target.

## Scenario coverage

`cases/case-matrix.json` defines the coverage target:

- `web`: HTTP Deployment with a Service.
- `worker`: Deployment without a Service.
- `batch`: one-shot Job.
- fault families: readiness probe 404, unschedulable selector, image pull
  failure, crash loop, missing ConfigMap, missing Secret, Service selector
  mismatch, unbound PVC, and Job failure.

The existing `bin/scenarios` harness implements the original five-phase,
two-fault lifecycle. The extended matrix runner is an additive implementation
target described in
[`docs/architecture/scenario-coverage.md`](../docs/architecture/scenario-coverage.md).
The historical harness must remain reproducible and must not be silently
replaced.

## Build and reproduce

Use a clean checkout and record the revision and executable digest before running
a comparison:

```sh
make build
git rev-parse HEAD
sha256sum bin/scenarios
```

Then follow [disposable incident checks](../docs/scenarios.md) for cluster setup,
guardrails, output layout and cleanup. Expected outcomes, controller plans and
fault labels stay outside the observer and model input.

## Review packets

The scripts under `review/` create private packet directories from retained
claim-review templates. They are intentionally separate from model input and
from the public case matrix.

```sh
python3 evaluation/review/prepare_single_review.py --help
python3 evaluation/review/prepare_blinded_reviews.py --help
```

Reviewer packets contain model claims and operational evidence. Treat them as
private data: do not commit packets, condition maps, keys or retained artifacts.

## Scope

This material supports evaluation and artifact review. It does not establish
diagnosis accuracy by itself, and it does not make model output part of the
case-matrix contract.
