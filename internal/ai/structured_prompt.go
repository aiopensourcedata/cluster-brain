package ai

const assessmentExample = `{"schemaVersion":"cluster-brain/diagnosis/v1","disposition":"assessment","observations":[{"id":"O1","text":"A fact explicitly reported in the returned evidence","evidenceIds":["E1"]}],"possibleCauses":[],"uncertainty":["Explain any missing information"],"nextChecks":[]}`

const abstentionExample = `{"schemaVersion":"cluster-brain/diagnosis/v1","disposition":"abstained","abstentionReason":"Explain why a supported assessment cannot be provided","observations":[],"possibleCauses":[],"uncertainty":["Describe the missing evidence"],"nextChecks":[]}`

const structuredInstruction = `Return only one JSON object, no markdown or surrounding prose. Select exactly one response branch:
1. assessment: include at least one evidence-backed observation and OMIT abstentionReason entirely. Put missing information and limitations in uncertainty. A healthy reported workload is a valid assessment: use its supported status observations and possibleCauses: []. Missing metrics, logs or a complete graph do not by themselves prevent reporting the facts that are available. An unknown root cause does not require inventing one.
Assessment shape (replace placeholder text and references with actual evidence):
` + assessmentExample + `
2. abstained: include a nonempty abstentionReason and possibleCauses: []. Explain why the evidence cannot support an assessment. Supported observations may still be included.
Abstention shape:
` + abstentionExample + `
Use JSON arrays, never null, for observations, possibleCauses, uncertainty, nextChecks, and every reference list. All four top-level arrays are required. uncertainty must be nonempty. Keep the answer concise; array maxima are limits, not targets.
Maximum: 8 observations, 5 possible causes, 8 uncertainty items, 8 next checks. Each text is at most 512 bytes and each reference list at most 8 IDs. Observation IDs are O1, O2, etc.; each observation has id, text, evidenceIds with at least one reference.
Only include a possible cause when its supporting evidence directly supports that explanation. Each cause has id (C1, C2, etc.), text, supportingEvidenceIds (nonempty), conflictingEvidenceIds (possibly []), and uncertainty (nonempty). Unavailable, disabled, truncated or not-applicable evidence cannot support or contradict a cause. Empty findings/events lists do not positively establish a causal explanation or prove that no warnings exist. Support and conflict lists must not overlap. Do not turn rollout history or a Ready status into an unsupported current incident.
Each next check has text, evidenceIds (possibly []), and scopeRequirement: current, additional, or unknown. Suggestions are not authorization and have not been executed.
Use only exact returned evidence IDs in reference arrays. Never place [E1]-style citations in text fields. Never copy example facts or invent causes to fill a field. No actions, commands, approvals, or extra fields.`
