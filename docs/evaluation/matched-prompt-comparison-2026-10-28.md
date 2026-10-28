# Exploratory matched prompt comparison: 28 October 2026

This retrospective comparison runs the preserved `snapshot-v2` and current
`snapshot-v3` workflows on the same 15 fresh snapshot inputs. It was initiated
after the v3 batch had completed, so it is exploratory and was not preregistered
as a confirmatory experiment.

## Matched protocol

Both plans bind the same 15 case IDs, bundle hashes and sanitized input hashes,
with one response per case. They use the DeepSeek provider, requested alias
`deepseek-flash`, 16,384 context tokens, 4,096 maximum output tokens, and the
same fixed-context strategy. No slot was retried. The model provider's routed
model identity is unknown for both cohorts.

The v2 plan uses the preserved executable from revision
`41cc36dad730960633489850ac15cb9f04df67ce`, recorded as a modified build. The
v3 plan uses a clean executable from revision
`6566cf85410cc5b8d62f9b3654fa5b27d2a90d04`. Thus, the runs differ in prompt
version and executable provenance; this is not an isolated prompt-only
ablation. They also ran at different times, and the provider does not expose a
verified routed model or deterministic seed in the saved artifacts.

## Structural outcomes

| Prompt | Recorded slots | Structurally complete | Failed validation | Median elapsed time |
|---|---:|---:|---:|---:|
| `snapshot-v2` | 15/15 | 8/15 | 7/15 | 4.80 s |
| `snapshot-v3` | 15/15 | 15/15 | 0/15 | 4.70 s |

All seven v2 failures were recorded as `structured_response_invalid`. Pairing
by case ID, seven cases failed structurally under v2 and completed under v3;
eight completed under both; none completed under v2 and failed under v3. By
phase, v2 completed 2/3 baselines, 0/3 captures for each incident phase, and
3/3 captures for each recovery phase. V3 completed all 15 cases.

The valid v2 answers contain 61 claims. The v3 answers contain 120 claims. All
181 claims remain unreviewed; failed v2 outputs do not supply claims for review.
The generated review templates are retained privately.

## Interpretation limits

This result shows a difference in structural response acceptance on these
matched inputs. It does not establish diagnosis accuracy, correctness of causes,
better operational outcomes, or a causal effect of the prompt change. The
executable changed alongside the prompt, the v2 build was modified, the routed
provider model is unknown, and no independent human labels have been applied.
The latency medians are descriptive and do not support a speed comparison.

The inputs are repeated runs of one application and image, on one Kubernetes
1.34.0 kind cluster, with two fault types and a fixed phase order. Related
resource evidence is partial in every bundle and truncated in 12. These runs
are not independent applications or fault families, and do not establish
generalization beyond this scenario.

For a confirmatory comparison, freeze the protocol before collecting or
examining outputs, use clean pinned executables for both conditions, record
provider routing/usage when available, and evaluate on additional applications,
fault families, healthy controls and missing-data cases. Blind at least two
independent reviewers to prompt condition, then adjudicate disagreements using
case evidence established independently of model answers.

## Private artifacts

The v2 plan, batch ledger, results, coverage report and review template are in
the ignored directory `artifacts/evaluations/fresh-v2-comparison-2026-10-28/`.
The paired v3 artifacts are in
`artifacts/evaluations/fresh-validation-hc48dwhd/`. These files contain
operational evidence and model text; neither set is committed. The published
record contains aggregate counts only. The [condition-blinded review
protocol](blinded-review-protocol.md) describes how to prepare private reviewer
packets and import the annotations after they are locked.
