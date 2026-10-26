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
| `cohorts` | Groups matching provider, requested/routed model, strategy, prompt, context/output limits, build revision and modified-build state |
| `snapshots` | Attempts and configuration groups per recorded source hash, first recorded outcome and eventual completion |
| `latency` | Median elapsed interpretation time, separately for all, complete and failed attempts; absent populations are `null` |
| `duplicateCopies` | Identical copies excluded from attempt counts, including differently indented JSON |
| `rejected`, `ignored` | Relative filenames and static issue codes, without raw input/error bodies |
| `mixedConfiguration` | More than one recorded configuration group is present |
| `notices` | Interpretation and privacy limits |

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
- Missing cases or unrecorded requests cannot be detected without an independent
  case/run manifest. A directory containing only successes is still incomplete
  evidence about reliability.

Independent claim review, case manifests, standardized batch execution and live
retrieval comparisons are subsequent steps. Expected outcomes and human reviews
must stay outside all investigator/model input.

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
