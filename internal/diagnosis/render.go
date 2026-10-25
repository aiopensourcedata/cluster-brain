package diagnosis

import "strings"

// Render projects a validated answer into plain text for existing stream clients.
// Citation labels are generated from typed references, never parsed from prose.
func (a Answer) Render() string {
	var out strings.Builder
	if a.Disposition == "abstained" {
		out.WriteString("Diagnosis withheld: " + a.AbstentionReason + "\n\n")
	}
	if len(a.Observations) > 0 {
		out.WriteString("Observations\n")
		for _, o := range a.Observations {
			out.WriteString("- " + o.Text + refs(o.EvidenceIDs) + "\n")
		}
	}
	if len(a.PossibleCauses) > 0 {
		out.WriteString("\nPossible causes\n")
		for _, c := range a.PossibleCauses {
			out.WriteString("- " + c.Text + refs(c.SupportingEvidenceIDs) + "\n")
			if len(c.ConflictingEvidenceIDs) > 0 {
				out.WriteString("  Conflicting evidence:" + refs(c.ConflictingEvidenceIDs) + "\n")
			}
			out.WriteString("  Uncertainty: " + c.Uncertainty + "\n")
		}
	}
	out.WriteString("\nUncertainty\n")
	for _, u := range a.Uncertainty {
		out.WriteString("- " + u + "\n")
	}
	if len(a.NextChecks) > 0 {
		out.WriteString("\nSuggested next checks (not executed)\n")
		for _, check := range a.NextChecks {
			out.WriteString("- " + check.Text + refs(check.EvidenceIDs) + " (suggested scope: " + check.ScopeRequirement + ")\n")
		}
	}
	return out.String()
}

func refs(ids []string) string {
	var out strings.Builder
	for _, id := range ids {
		out.WriteString(" [" + id + "]")
	}
	return out.String()
}
