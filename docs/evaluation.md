# Offline investigation evaluation

`investigation report` inventories saved snapshot-diagnosis attempts without
contacting Kubernetes or a model provider. It retains successful and failed
attempts, checks artifact integrity, and groups recorded configurations. This is
an operational report, not an automatic diagnosis-accuracy score.

## Run

```sh
make build
mkdir -p artifacts/evaluations
CB_EVAL_DIR=$(mktemp -d artifacts/evaluations/pilot-XXXXX)
./bin/investigation report \
  -dir artifacts/investigations \
  -out "$CB_EVAL_DIR/report.json"
```

The input directory is explicit. The scanner reads at most 512 regular JSON
files, 4096 directory entries and eight path components; each file is limited
to 2 MiB. Symlinks are refused, rooted opens prevent escapes, and cancellation is
honored. Other valid JSON schemas are listed as ignored. Broken, ambiguous,
hash-mismatched or inconsistent artifacts are listed as rejected, not classified
as model failures. A scan-bound or directory-read failure produces no report.

Output uses `O_EXCL` and mode `0600`; an existing file or symlink is never
replaced. A completed report with rejected files is saved with a nonzero exit
status. Valid recorded provider/model failures do not make the report command
fail. Default evaluation output is Git-ignored and excluded by the Docker
artifact-directory rule. Files remain private and are never uploaded.

## Contract

Schema: `cluster-brain/evaluation/v1`.

| Field | Meaning |
|---|---|
| `counts` | All unique retained attempts, completed/failed attempts, assessments/abstentions, distinct snapshot/input hashes, first-attempt and eventual structural completion counts |
| `attempts` | Stable content ID, relative source filenames, cohort/source/input identifiers, recorded timing, outcome, static failure metadata and claim counts; no claim text or raw evidence |
| `cohorts` | Groups matching provider, requested/routed model, strategy, prompt, context/output limits, build revision/modified state and available binary/endpoint/policy metadata |
| `snapshots` | Attempts and configuration groups per recorded source hash, first recorded outcome and eventual completion |
| `latency` | Median elapsed interpretation time, separately for all, complete and failed attempts; absent populations are `null` |
| `duplicateCopies` | Identical copies excluded from attempt counts, including differently indented JSON |
| `rejected`, `ignored` | Relative filenames and static issue codes, without raw input/error bodies |
| `mixedConfiguration` | More than one recorded configuration group is present |
| `notices` | Interpretation and privacy limits |
| `reviews` | Optional human-label coverage, per-reviewer judgments and disagreement counts; never automatic semantic accuracy |
| `planCoverage` | Optional fixed-plan slots, missing/repeated results, unplanned attempts and incompatible bindings |

Input hashes are verified against compact JSON. Duplicate JSON keys, unknown
artifact fields, invalid response contracts, unknown citations, unsupported
snapshot tools and inconsistent outcomes are rejected. Source bundle hashes are
reported identifiers; this command does not independently authenticate artifacts
or locate original bundles. Conflicting records of the same configuration,
input and start time are rejected together rather than counted twice or choosing
one silently. First outcomes use recorded start times; tied contradictory
outcomes are labeled ambiguous. Files can be copied or edited by their owner;
validation is not proof that an inference request happened.

Reports are deterministic for unchanged files, relative paths and contents. No
current timestamp or random report ID is added. Report filenames/model metadata
can still reveal operational context. Raw resource data, model claim text,
provider bodies, controller expectations and credentials are not copied into the
summary. Use trusted local artifacts; unknown secrets cannot be reliably detected
in arbitrary filenames or imported configuration strings.

## Interpretation

- Completion means a structurally valid assessment or abstention with valid
  references. It does not establish semantic support, correct root cause or
  successful incident handling.
- Keep first-attempt failures and all retries. Eventual completion alone conceals
  invalid responses, provider failures and additional latency.
- Distinct snapshot hashes are not independent incidents. Five phases of one
  application with two faults are not five independently reproduced failures.
- A cohort matches recorded metadata only. Unknown routed model identities,
  model aliases, modified/missing build information, and unrecorded environment
  settings still limit reproducibility. Aggregate mixed-configuration timings
  are descriptive, not controlled comparisons.
- Elapsed interpretation time is not detection or recovery time. The report
  cannot measure availability, MTTR, actual tokens, monetary cost or policy
  violations from these artifacts; it does not invent zero measurements.
- Without `-plan`, missing cases or unrecorded requests cannot be detected without an independent
  case/run manifest. A directory containing only successes is still incomplete
  evidence about reliability.

Claim-review templates and review summaries are available below. [Fixed case
manifests and planned single-slot execution](experiments.md) provide optional
coverage checks. A [resumable runner](batch-runner.md) executes fixed slots and
retains local intent records. Live retrieval comparisons remain subsequent work.
Expected outcomes and human reviews stay outside model input.

`scripts/prepare_blinded_reviews.py` creates private A/B reviewer packets from
the retained templates and snapshots. The mapping stays in a separate private
file; answer differences can still reveal the condition. Structural completion,
claim support and independently adjudicated diagnosis accuracy remain separate
measures.

## Executed pilot inventory

The first local report processed 18 retained attempts over five snapshot hashes:
five structurally completed assessments, 13 failed attempts and five recorded
configuration groups. No files were rejected. All five snapshots eventually had
a completed interpretation, but none completed on its first retained attempt
across that mixed-configuration history. These are descriptive workflow counts,
not a diagnosis-accuracy rate or a controlled model comparison. Tests cover
corruption, duplicate/conflicting records, bounds, private output, cancellation,
path isolation and deterministic reporting. No new inference or cluster operation
was needed to generate this report.

## Independent claim review

Generate a private template from completed outputs. Failed attempts remain in
report counts but have no accepted claims to review:

```sh
./bin/investigation review-template \
  -dir artifacts/investigations \
  -out "$CB_EVAL_DIR/review-template.json"
```

Use `-cohort COHORT_ID` to limit scope to one configuration group. The template
uses schema `cluster-brain/claim-review/v1` and starts every verdict at
`unreviewed`, with no assigned reviewer or timestamp. It includes observations
and possible causes, the original citations/support/counter-evidence, causal
uncertainty, overall limitations and disposition. It contains model text and
relative source filenames; treat it as sensitive operational data. Next-check
suggestions and case-level diagnosis accuracy are not scored by this workflow.

A reviewer should inspect the original artifact's `input.evidence` and assess the
claim as worded, including its qualifications. Citation existence alone is not
support. Expected case outcomes should be established independently from the
controller/source evidence, before judging model performance; never derive them
from model answers. For independent ratings, reviewers should not see each
other's verdicts before adjudication.

Edit only:

- `reviewer`: a consistent reviewer identifier or pseudonym, not an API key.
- `reviewedAt`: actual review time as an RFC3339 timestamp after the interpretation.
- Each claim's `verdict`, `checkedEvidenceIds` and `rationale`.

Do not rewrite the claim, qualifications, disposition, source hashes, attempt
ID or original citations. Do not delete claims to hide unreviewed entries.
Incomplete review is allowed: leave those verdicts `unreviewed` with empty
rationale and checked-evidence arrays. An included attempt must retain all its
claims. The attempt content ID prevents applying old reviews to edited answers.

| Verdict | Use |
|---|---|
| `supported` | Checked evidence backs the statement as worded |
| `partially_supported` | Some content is backed, but other parts or the strength of the claim are not |
| `unsupported` | Checked evidence does not substantiate the claim; this need not mean it is false in the real system |
| `contradicted` | Checked evidence directly conflicts with the claim |
| `unverifiable` | Required observations are absent or insufficient for a decision |
| `unreviewed` | No judgment has been made |

Every completed judgment needs a reviewer, timestamp, at least one checked
retained evidence ID and a nonempty rationale (at most 2048 bytes). A checked ID
may cite counter-evidence elsewhere in the same retained input. Unsupported and
unverifiable judgments require a documented reason; decide borderline cases
using an agreed annotation protocol. These labels do not establish causal truth
beyond available evidence. Reviewer identities and timestamps are self-reported,
not authenticated or independently certified by the CLI.

Summarize completed or partial reviews without sending them to a model:

```sh
./bin/investigation report \
  -dir artifacts/investigations \
  -reviews "$CB_EVAL_DIR/reviewer-a.json" \
  -reviews "$CB_EVAL_DIR/reviewer-b.json" \
  -out "$CB_EVAL_DIR/report-reviewed.json"
```

`-reviews` accepts up to eight explicit regular files. Omit the second flag for
one reviewer. Use distinct output paths to preserve earlier reports. Duplicate
reviews by the same reviewer for the same attempt are rejected. Multiple raters'
labels stay separate; disagreements are counted without choosing a winner or
manufacturing consensus. Invalid/stale annotations produce no annotated report.

The optional `reviews` summary contains available claims, unique claims reviewed,
per-reviewer judgment/verdict counts and disagreements. Raw claim text and human
rationales are excluded from that summary. An unedited template produces zero
reviewed claims, not perfect accuracy. This implements a review workflow; it does
not supply independent expert judgments, case-level ground truth, reviewer
agreement statistics, or automated semantic accuracy scores.

The actual pilot review template contains five completed outputs and 48 claims;
all remain unreviewed. Applying it to the report yields zero reviewed claims.
This verifies the annotation plumbing without fabricating expert judgments.
Regression tests cover stale/altered claims, preserved causal/global uncertainty,
unknown evidence, duplicate reviewers, disagreements, ambiguous verdict fields,
private output and refusal to create reports from invalid annotations.

## First fixed live batch

On 27 October 2026, the frozen DeepSeek plan recorded all 15 slots in one
configuration: seven accepted assessments and eight structural validation
failures. All six fault-phase responses were rejected; the accepted responses
were baseline/recovery assessments. No slots were retried or left missing.
The new template contains 51 claims, all still unreviewed. See the
[complete run record](evaluation/pilot-batch-2026-10-27.md) for phase-level
outcomes, executed checks and limitations. This later batch remains separate
from the earlier 18-attempt mixed-configuration history.

New failed attempts can include safe `attempts[].validation` shape diagnostics;
see [structured-output checks](structured-output.md). Historical generic failures
are preserved without inferring missing details or changing their outcomes.

## Separate v3 live batch

The [v3 run record](evaluation/pilot-v3-2026-10-27.md) reports 15/15 structurally
accepted responses on matched snapshots/settings, including 6/6 fault-phase
responses, without retries. Its template has 117 claims, all unreviewed. Selected
temporal and causal statements still need semantic scrutiny. The observed
completion improvement is a development-set result, not diagnosis accuracy or
a randomized prompt-only comparison; all v2 artifacts remain unchanged.

On 28 October 2026, v3 completed structurally on 15/15 fresh snapshots; v2
completed on 8/15 of the same snapshots. Seven v2 results failed schema
validation, while all v3 results passed. The fresh v3 review template contains
120 unreviewed claims. Together with the earlier 117-claim v3 cohort, 237 claim
instances remain unreviewed. This is an exploratory structural comparison: v2
used a modified build, the comparison was post hoc, and the provider's routed
model identity is unknown. These same-family results do not establish diagnosis
accuracy or superiority. Private artifacts remain under
`artifacts/evaluations/` and are not committed.

### Latency, accounting, and charts

New snapshot diagnoses include optional `measurements`: elapsed generation time,
first nonempty content time, provider-reported model ID, and token counts where
supplied. OpenRouter cost is retained when supplied; direct OpenAI/DeepSeek and
Ollama do not imply a billed cost. Missing fields remain unknown, including on
interrupted streams. Ollama zero counters are omitted because its SDK does not
distinguish omitted counters from zero. The reported model ID is not independent
verification of routing. Historical files remain unchanged.

Build `bin/investigation` from the current code, run a new explicitly authorized
batch, then create a validated report and figures:

```sh
bin/investigation report -dir PATH_TO_RESULTS -out NEW_REPORT.json
python3 -m venv /tmp/cluster-brain-plots
/tmp/cluster-brain-plots/bin/pip install matplotlib
/tmp/cluster-brain-plots/bin/python scripts/plot_evaluation.py \
  --report 'Condition name=NEW_REPORT.json' --out NEW_PRIVATE_CHART_DIRECTORY
```

The chart tool includes failed attempts in snapshot latency, exports point-level
CSV and coverage counts, and skips cost or claim-support plots when observations
are absent. This is snapshot interpretation latency, not live investigation or
incident recovery time. To plot human claim judgments, generate the report with
validated `-reviews` inputs; reviewers remain separate and their claim support
labels are not diagnosis accuracy.

Optional `--pricing PRICING.json` produces a separate **uncached list-price
estimate**, never billed cost. The versioned JSON must contain
`schemaVersion: "cluster-brain/pricing/v1"`, `asOf`, an official pricing `source`,
and `models` entries keyed by `provider/reported-model-id`, each with decimal
string `inputUsdPerMillion` and `outputUsdPerMillion`. Supply verified rates for
the experiment date. Unknown model IDs and missing usage are excluded; cache
rates, discounts, hosting, taxes and invoice adjustments are not modeled.
Independent incident labels and adjudicated semantic judgments are still required
before reporting diagnostic accuracy. No script assigns those labels automatically.

### Local matched live-pipeline controls

`cmd/live-study` runs the production investigator locally against synchronized
client-go inventory. It is separate from snapshot interpretation and introduces
no public API mode or write operation. Three conditions share the same approved
related-resource scope, question, retrieval strategy and explicit call/byte caps:

- `deterministic-findings`: fixed status, health findings, events and relationship
  tools; no provider is constructed. Its output is observations, not a diagnosis.
- `fixed-tools-model`: the same fixed collection plus one structured interpretation.
- `bounded-live`: the existing model tool-selection, bounded collection and
  structured interpretation path, normally two provider calls.

The fixed control is a prespecified retrieval baseline, not an oracle supplied
with the live condition's resulting evidence. Different evidence sets are an
intended treatment effect; all tool targets still come from platform approval.
The interpretation prompt/schema are shared. Planning adds a provider request and
its cost; the runner records it rather than concealing it in a latency average.

Create a private case file with evaluator identifiers, a verified resource UID
and explicit budgets (example values below are configuration, not study results):

```json
{
  "id": "incident-001",
  "incidentGroup": "realization-001",
  "application": "application-a",
  "faultFamily": "controller-verified-family",
  "split": "development",
  "target": {"kind": "Deployment", "namespace": "study-001", "name": "application"},
  "expectedUid": "REPLACE_WITH_ACTUAL_RESOURCE_UID",
  "question": "Assess the workload state, supported causes, uncertainty and next checks.",
  "maxToolCalls": 12,
  "evidenceBudgetBytes": 16384
}
```

Case/application/fault/split labels are withheld from model prompts. They are
operator assertions, not independently verified ground truth. Independently verify
incidents and labels, use opaque resource names, freeze tuning choices, and group
held-out splits by application and fault mechanism before running the study.
Lifecycle phases and repeated responses remain nested within `incidentGroup`.

Build from a clean committed revision and run with an existing **read-only**
Kubernetes credential, installed local model, and explicit sharing consent:

```sh
go build -o bin/live-study ./cmd/live-study
bin/live-study -kubeconfig /path/to/read-only.kubeconfig \
  -case /path/to/private-case.json -provider ollama -model INSTALLED_MODEL \
  -endpoint http://127.0.0.1:11434 -seed 20261029 \
  -share-context -out artifacts/evaluations/live-incident-001
```

Cloud runs additionally need `-api-key-file` and `-allow-paid-models`. No key is
accepted directly as an argument. Unknown/modified builds are rejected unless
`-allow-development-build` is explicitly supplied; those runs are development
checks, not frozen confirmatory evidence. The manifest pins the binary digest,
revision, configuration, case digest, seed and randomized condition order. One
global seed produces case-specific orders; preserve all planned slots and failed
outcomes. Results are private files with mode 0600 in a new 0700 directory.

Each completed condition is saved immediately, with evidence, retrieval accounting,
structured outputs, prompts and prompt hashes, provider accounting where reported,
and safe failure diagnostics. Bounded generation outputs are retained privately,
including malformed responses; oversized outputs are marked truncated and omitted.
Do not publish these files without checking them for sensitive cluster data.

Namespace inventory UID/resourceVersion fingerprints before and after each
condition flag drift relative to the case's initial state. Changed scope identities
fail approval checks. Fingerprints do not establish atomic state, freshness, or
current watch connectivity; sync and historical watch warnings are retained.
Missing result files are unexecuted/missing planned conditions, not successes.
An interrupted run must be accounted for from its manifest and saved conditions.

These are local service comparisons, excluding HTTP authentication, browser
transport and distributed deployment overhead. The runner uses warm informer
inventory and fresh service/provider instances per condition. It does not test
Kubernetes RBAC attacks, inject faults, establish case truth, enforce disjoint
splits across case files, perform human review, or calculate semantic accuracy.
Software regression fixtures are synthetic and must never enter study denominators.
Principal effectiveness, adversarial, overhead and graceful-degradation experiments
remain to be executed; the earlier snapshot cohorts remain unchanged.
