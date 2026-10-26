package evaluation

import "sort"

func median(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	v := values[len(values)/2]
	if len(values)%2 == 0 {
		v = (v + values[len(values)/2-1]) / 2
	}
	return &v
}

func summarize(attempts []Attempt) (Counts, Latency) {
	c := Counts{Attempts: len(attempts)}
	sources, inputs := map[string][]Attempt{}, map[string]bool{}
	all, complete, failed := []float64{}, []float64{}, []float64{}
	for _, a := range attempts {
		sources[a.SourceSHA256] = append(sources[a.SourceSHA256], a)
		inputs[a.InputSHA256] = true
		all = append(all, a.DurationSeconds)
		if a.Outcome == "complete" {
			c.Complete++
			complete = append(complete, a.DurationSeconds)
		} else {
			c.Failed++
			failed = append(failed, a.DurationSeconds)
		}
		if a.Disposition == "assessment" {
			c.Assessments++
		}
		if a.Disposition == "abstained" {
			c.Abstentions++
		}
	}
	c.UniqueSnapshots, c.UniqueInputs = len(sources), len(inputs)
	for _, a := range sources {
		if firstOutcome(a) == "complete" {
			c.FirstAttemptComplete++
		}
		for _, row := range a {
			if row.Outcome == "complete" {
				c.EventuallyComplete++
				break
			}
		}
	}
	return c, Latency{median(all), median(complete), median(failed)}
}

// Attempts are in recorded start-time order. Tied contradictory outcomes are
// ambiguous, not arbitrarily declared a first-attempt success.
func firstOutcome(rows []Attempt) string {
	first := rows[0]
	for _, a := range rows {
		if a.StartedAt.Equal(first.StartedAt) && a.Outcome != first.Outcome {
			return "ambiguous"
		}
	}
	return first.Outcome
}

func (d *Dataset) summarize() {
	r := &d.Report
	r.Counts, r.Latency = summarize(r.Attempts)
	cohorts, sources := map[string][]Attempt{}, map[string][]Attempt{}
	for _, a := range r.Attempts {
		cohorts[a.CohortID] = append(cohorts[a.CohortID], a)
		sources[a.SourceSHA256] = append(sources[a.SourceSHA256], a)
	}
	for id, rows := range cohorts {
		config := d.records[rows[0].ID].config
		counts, latency := summarize(rows)
		warnings := []string{"recorded_configuration_only"}
		if config.RoutedModel == "unknown" {
			warnings = append(warnings, "routed_model_unknown")
		}
		if config.BuildRevision == "" {
			warnings = append(warnings, "build_revision_missing")
		}
		if config.BuildModified == nil {
			warnings = append(warnings, "build_state_unknown")
		} else if *config.BuildModified {
			warnings = append(warnings, "modified_build")
		}
		r.Cohorts = append(r.Cohorts, Cohort{id, config, counts, latency, warnings})
	}
	sort.Slice(r.Cohorts, func(i, j int) bool { return r.Cohorts[i].ID < r.Cohorts[j].ID })
	for source, rows := range sources {
		ids := map[string]bool{}
		completed := false
		for _, a := range rows {
			ids[a.CohortID] = true
			completed = completed || a.Outcome == "complete"
		}
		cohortIDs := []string{}
		for id := range ids {
			cohortIDs = append(cohortIDs, id)
		}
		sort.Strings(cohortIDs)
		r.Snapshots = append(r.Snapshots, Snapshot{source, len(rows), firstOutcome(rows), completed, cohortIDs})
	}
	sort.Slice(r.Snapshots, func(i, j int) bool { return r.Snapshots[i].SourceSHA256 < r.Snapshots[j].SourceSHA256 })
	r.MixedConfiguration = len(cohorts) > 1
	r.Notices = []string{
		"Completion means schema/reference validation, not claim accuracy. Abstention is a valid format, not a correct incident diagnosis.",
		"All retained attempts are counted; identical copies are deduplicated. Eventual completion must not replace first-attempt outcomes.",
		"Cohorts match recorded configuration only. Unknown routed models and modified/missing builds limit reproducibility; no controlled-comparison claim is established.",
		"Unique source hashes identify snapshots, not independent incidents or applications. Missing attempts/cases cannot be detected without an explicit run manifest.",
		"Input hashes are verified; source bundle hashes are reported identifiers, not independently authenticated or linked to original files by this scan.",
		"Latencies describe recorded interpretation elapsed time, not detection/recovery time. Mixed-configuration aggregate timings are descriptive only.",
		"Actual token usage, monetary cost, policy-violation rates and semantic accuracy are not measured here; no zero values are inferred for missing measurements.",
		"The private report contains relative filenames and model/build metadata. Raw evidence, model claim text, provider error bodies and controller outcomes are excluded.",
	}
}
