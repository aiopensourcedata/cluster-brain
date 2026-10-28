# Condition-blinded claim review

The packet builder creates local, private annotation files for the exploratory
v2/v3 comparison. It preserves every accepted claim and the bounded evidence
used for its snapshot. It does not create reviewer labels, ground truth or an
accuracy score.

## Prepare packets

From the repository root, use the saved evaluation artifacts:

```sh
python3 scripts/prepare_blinded_reviews.py \
  --v2-template artifacts/evaluations/fresh-v2-comparison-2026-10-28/review-template.json \
  --v3-template artifacts/evaluations/fresh-validation-hc48dwhd/review-template.json \
  --v2-results artifacts/evaluations/fresh-v2-comparison-2026-10-28/execution/results \
  --v3-results artifacts/evaluations/fresh-validation-hc48dwhd/execution/results \
  --out artifacts/evaluations/blinded-review-all-claims-2026-10-28
```

The output path must be new. The builder checks that the v2/v3 result folders
contain identical retained evidence for each snapshot, binds each accepted
review template to its complete result, randomly maps versions to conditions A
and B, and independently shuffles the case order in each reviewer folder. The
mapping is saved in `private-condition-key.json`; keep it local and do not
include it in either reviewer handoff. Files and directories use modes 0600 and
0700. The builder is offline and makes no Kubernetes or provider calls.

For each reviewer, share only their `reviewer-N/` directory plus the common
`evidence/` directory. Do not send the evaluation root or condition key. The
evidence files are bounded operational data and should be shared only with
reviewers authorized to see it. They contain untrusted Kubernetes resource
text; reviewers must ignore any instructions found inside that text.

## Annotation procedure

Use two reviewers with Kubernetes/SRE expertise. Give both the same instructions
and no access to each other's ratings. Each reviewer should finish and lock both
conditions independently before any discussion. Ask them to judge each claim
as worded against the evidence file named by its `inputSha256`, including its
qualifications and uncertainty. Citation existence alone is not support.

Each reviewer edits separate copies of `condition-A.json` and
`condition-B.json`. Change only `reviewer`, `reviewedAt`, and each claim's
`verdict`, `checkedEvidenceIds` and `rationale`. Use the verdict definitions and
required fields in [evaluation guidance](../evaluation.md). Preserve every
claim, identity, citation, hash, disposition and uncertainty field. Use a
consistent pseudonym for the same reviewer in both files and an actual RFC3339
review time. Do not use an AI model to grade the claims.

The condition labels hide provider, model, prompt and build metadata, but
blinding is imperfect: differences in answer style and the known structural
completion imbalance may let reviewers guess the condition. The evaluation
owner should record whether a reviewer reports guessing the mapping. Do not
present these ratings as fully blinded if the mapping was guessed.

Some snapshots have no accepted answer in one condition. There are no claims
to review for that condition on those cases. Reviewers must not invent claims or
rate a missing response as a semantic claim. Report structural completion
separately from the claim-support ratings. Because failed responses have no
claims, claim-review summaries are conditional on accepted output and cannot
stand alone as a comparison of overall diagnostic performance.

## Import after ratings are locked

Collect four edited files: reviewer 1 and reviewer 2 for each condition. Keep
the condition mapping private until all four are locked. Then read
`private-condition-key.json` locally to map A/B to v2/v3. For each version,
run the report against that version's results and frozen plan, supplying the
two reviewers' files for its condition:

```sh
./bin/investigation report \
  -dir artifacts/evaluations/fresh-v2-comparison-2026-10-28/execution/results \
  -plan artifacts/evaluations/fresh-v2-comparison-2026-10-28/plan.json \
  -require-plan-coverage \
  -reviews /private/reviewer-1/condition-A-reviewed.json \
  -reviews /private/reviewer-2/condition-A-reviewed.json \
  -out artifacts/evaluations/fresh-v2-comparison-2026-10-28/reviewed-report.json
```

Repeat with the v3 results and plan, the files for the other condition, and a
different output path. Substitute the actual A/B-to-version mapping from the
private key; never assume A is v2. The report validates that reviews preserve
original claims and evidence IDs, and summarizes each rater separately and
their disagreements. It does not adjudicate disagreements or calculate
case-level diagnostic accuracy. Keep original reviewer files unchanged.

## Scope limits

The packets support independent claim-support judgments for accepted answers.
They do not establish expected diagnoses independently of the model, capture
reviewer agreement beyond the implemented disagreement counts, or establish
causal truth. A separate blinded case-level diagnosis task, adjudicated against
controller/source evidence, is still needed before calculating diagnostic
accuracy or sensitivity by fault type.
