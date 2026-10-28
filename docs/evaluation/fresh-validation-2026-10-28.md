# Fresh snapshot validation: 28 October 2026

This record reports the first fixed model batch on the fresh snapshots captured
on 27 October. It is separate from the earlier development batches. The prompt
version and interpretation plan were frozen before these workload captures.

## Protocol

- 15 planned cases: three baselines, six incident captures and six recovery
  captures across three sequential workload lifecycles.
- One planned response per snapshot; no retries or configuration overrides.
- DeepSeek provider, requested model alias `deepseek-flash`, `snapshot-v3`,
  `fixed-context-v1`, 16,384 context tokens and 4,096 maximum output tokens.
- Clean interpreter build from revision `6566cf85410cc5b8d62f9b3654fa5b27d2a90d04`;
  modified-build flag was false.
- Paid-model use and sharing of the sanitized snapshot context with the
  provider were explicitly enabled for this run.
- The plan bound all 15 cases to distinct snapshot and input hashes. Execution
  was sequential through the resumable batch runner.

## Results

All 15 slots were recorded as complete, with zero failed, missing, repeated,
unplanned or incompatibly bound slots. The report found 15 distinct snapshots,
15 distinct inputs, one configuration cohort and three controller-run groups.
All responses were structurally valid assessments; none abstained. The median
recorded interpretation time was 4.70 seconds. This is provider-call elapsed
time, not incident detection or recovery time.

The outputs contain 120 claims: 114 observations and six possible causes. They
are all **unreviewed**. Structural completion establishes that the response
matched the schema and its references passed validation; it does not establish
that the claims are supported, that the causes are correct, or that a user could
resolve an incident from the answer. The generated review template is retained
privately for independent annotation.

The requested model was `deepseek-flash`, but the provider's routed model
identity was not recorded. This limits exact model reproducibility. The run
does not measure token use, monetary cost, diagnosis accuracy, reviewer
agreement, resource overhead, availability or recovery-time improvement.

## Scope and interpretation

These cases extend evaluation beyond the original five saved snapshots, but
they remain from the same application, fixture image, Kubernetes 1.34.0 kind
cluster, two fault types and fixed five-phase lifecycle. The three new
controller-run groups are repeated executions, not independent applications or
fault families. Each evidence bundle's related-resource scope is partial; 12 of
15 are also marked truncated. The model therefore received bounded context, not
a complete or atomic cluster view.

The result supports a narrow claim: the frozen workflow produced one
schema-valid, reference-valid assessment for each of 15 planned fresh
snapshots, without a recorded retry or slot failure. It does not support a claim
of diagnostic accuracy or superiority over another prompt, model, retrieval
strategy, dashboard or operator.

The next evaluation work is independent, blinded claim review and case-level
ground-truth adjudication, followed by a matched comparison or retrieval
ablation on a protocol fixed before examining the labels. Broader applications,
fault families, healthy controls, missing-data cases and overhead measurements
are still needed.

## Private artifacts and reproduction

Raw bundles, model outputs, the plan, slot ledger, coverage report and review
template are in the ignored directory
`artifacts/evaluations/fresh-validation-hc48dwhd/`. They contain sensitive
operational context and are not committed. The published record is sanitized;
it does not expose resource contents, claim text, credentials, provider bodies
or per-slot identifiers.

The private `coverage.json` was generated with `report -plan ...
-require-plan-coverage`; it reports complete coverage for all 15 planned slots.
`review-template.json` contains all 120 claims with verdict `unreviewed`. Do
not change those verdicts without actual evidence inspection by named reviewers.

This validation must remain separate from the earlier development batches.
Changing the prompt or selecting outputs based on these results would make this
set a development set for subsequent comparisons.
