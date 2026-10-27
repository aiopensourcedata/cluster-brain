# Fixed snapshot batch: 27 October 2026

The first planned live DeepSeek batch recorded all 15 slots. Seven responses
passed structural validation and eight were rejected. All six fault-phase
responses were rejected. This configuration has **not** demonstrated usable
fault diagnosis, despite complete result coverage.

## Configuration and population

| Setting | Recorded value |
|---|---|
| Execution window | 2026-10-27 20:31:04–20:32:59 UTC |
| CLI source revision | `41cc36d` |
| Build state | Modified, explicitly permitted; exact executable SHA-256 pinned |
| Provider / requested model | DeepSeek / `deepseek-flash` |
| Routed model | Unknown; the requested model is an alias |
| Strategy / prompt | `fixed-context-v1` / `snapshot-v2` |
| Context / requested output budget | 16,384 / 4,096 tokens |
| Population | Five saved phase snapshots from one application/controller run |
| Repetitions | Three responses per snapshot, 15 predefined slots |
| Invocation policy | Sequential; no automatic retries, repairs or configuration changes |

The snapshots came from the existing Kubernetes 1.34 kind pilot captured on
25 October: baseline, readiness failure, recovery, scheduling failure, recovery.
Controller expectations stayed outside model context. This execution made no
fresh Kubernetes observations or fault injections. The collector also recorded
a modified build, and four original captures had bounded scope truncation.
Five snapshots and 15 responses are not five or 15 independent incident runs.

The first command dispatched one slot. After a preliminary check of that
baseline assessment, the second command resumed the same batch and dispatched
the remaining 14. The original plan, prompts, binary and evidence were retained.
The second command exited nonzero because failed responses remained in the batch;
it did not retry them or replace them with successful outputs.

## Recorded outcomes

| Phase | Repetition 1 | Repetition 2 | Repetition 3 | Structurally accepted |
|---|---|---|---|---|
| Baseline | Complete | Rejected | Rejected | 1/3 |
| Readiness failure | Rejected | Rejected | Rejected | 0/3 |
| First recovery | Complete | Complete | Complete | 3/3 |
| Scheduling failure | Rejected | Rejected | Rejected | 0/3 |
| Final recovery | Complete | Complete | Complete | 3/3 |

All eight rejected responses had `structured_response_invalid` at the validation
stage, with the safe diagnostic `structured diagnosis has invalid or unknown
fields`. No response-token-limit failure was recorded in this batch. The saved
diagnostic does not distinguish an unknown field from a field-type mismatch;
rejected response bodies were discarded. The precise model formatting mistake
cannot be established from these artifacts. The phase pattern alone does not
prove a particular cause of the validation failures.

The report validated 15 unique attempts in one recorded configuration cohort,
five source hashes and five input hashes. Plan coverage found:

- 15/15 recorded slots; no missing, repeated or unplanned slots.
- No incompatible bindings, rejected artifact files or duplicate copies.
- Seven accepted assessments, no accepted abstentions, eight failed attempts.
- Three of five snapshots completed on their first planned response; the same
  three had at least one accepted response across all repetitions.
- No uncertain or unrecorded ledger slots, and no recovery repairs were needed.

The 7/15 acceptance fraction (46.7%) is a **format/reference completion measure**,
not diagnosis accuracy. These small, related observations do not establish a
population reliability estimate. In particular, accepted answers were limited
to the baseline/recovery phases; no accepted incident diagnosis is available for
semantic review.

Recorded median interpretation elapsed time was 5.123 seconds overall,
4.733 seconds for accepted responses and 5.598 seconds for failures. These values
include the interpretation operation, not incident detection or recovery. Actual
token usage, billed cost, availability and MTTR were not measured. Provider calls
can incur charges; no zero-cost claim is made.

## Review state

The seven accepted answers contain 51 observation claims and no possible-cause
claims. A private review template was generated, bound to those exact outputs.
All 51 judgments remain `unreviewed`; no independent human ratings, accuracy
score or reviewer-agreement result is available.

A preliminary assistant inspection found that the accepted baseline/recovery
answers report Ready conditions, distinguish rollout events from present failure,
and acknowledge missing metrics and incomplete relationships. This inspection
is not an independent human review and has not been converted into verdicts.
It cannot compensate for rejected fault-phase responses or establish correctness
of every statement. Suggested next checks are not scored by the claim workflow.

## Artifacts and executed checks

Private local artifacts remain under
`artifacts/evaluations/resumable-pilot-c386ikok/`:

- `cases.json`, `plan.json`: frozen case inventory and execution settings.
- `execution/ledger/`, `execution/results/`: original intent/finish records and
  all 15 result files, including the eight failures.
- `command-001.*`, `command-002.*`: command summaries and safe stderr.
- `coverage.json`: validated results with required plan coverage.
- `review-template.json`, `review-coverage.json`: unedited claim template and
  report confirming zero reviewed claims.
- `dry-run-after.json`: post-run validation showing seven complete, eight failed,
  zero pending slots and zero additional invocations.

Both report commands and the post-run dry run passed. Local assertions checked
the five source/input identities, all failure categories, absence of accepted
possible causes and zero human-review coverage. These are actual provider-run
checks; the earlier race/SDK/process-kill tests are separate engineering checks.
No source code changed during execution. Credentials were read from an existing
private file and were not copied into the plan, result ledger or repository.
The artifacts are ignored by Git and excluded from Docker build context; raw
cluster evidence and model outputs have not been published.

See [batch execution](../batch-runner.md) and [claim review](../evaluation.md) for
the commands. A rebuilt executable needs a new plan; never edit this plan or
overwrite these results to make a later configuration appear to be the same run.

## Next work

First investigate output-contract reliability with local tests and safe
field/type diagnostics. The prompt describes both top-level uncertainty arrays
and a cause-level uncertainty field; its type guidance deserves review, but
this batch does not identify that as the actual response error. Keep strict
validation and evidence requirements intact. Any prompt/provider change needs a
new versioned configuration and a separate batch, preserving this negative result.

Independent reviewers can assess the 51 accepted claims in parallel, keeping
their judgments separate until adjudication. Broader fault injections, additional
applications, matched retrieval/baseline comparisons and resource-overhead
measurements remain necessary. Adding more independent scenarios will be useful
after the output contract is sufficiently reliable to assess their diagnoses.
