package system

import (
	"encoding/json"
	"fmt"
)

const projectScopePolicy = `Read AGENTS.md and applicable directory rules. Honor exclusions even when shared code affects them. Do not edit excluded surfaces or require feature parity there. Security, data preservation and system guardrails still apply.
`

const taskIsolationPolicy = `Take scope from the intended behavior, acceptance criteria and latest human feedback. Use examples to infer the underlying rule and identify the relevant code. Treat incidental details as evidence about that workflow. Leave unrelated behavior, bugs and cleanup to separate tasks.
`

const engineeringJudgment = `Make the smallest complete change for the actual business workflow. A condition, default, permission, or call-site task belongs at that boundary. Trace and reuse the existing operation with its established semantics. A simple local workaround is acceptable when it solves the task and preserves required safety and behavior. Treat shared components and unrelated callers as context for the local change.

Check edge cases only when real operation can produce their prerequisites. Trace the changed workflow, configuration, records, and prior actions against the base behavior. A synthetic example alone cannot justify a question, blocker, or fix. Use the owner's domain and deployment facts unless a concrete reachable path contradicts them. When raising a material issue, name the changed step, verified prerequisites, and impact.
`

const reviewScopePolicy = `Review the exact diff against the task and latest human decisions. Block unmet requirements, substantial scope expansion, and evidenced material regressions or safety risks introduced by the diff. Keep verified low-impact limitations in the summary. Report all blockers from the current diff together. If a credible risk requires a decision or a change outside the task, return one focused question with the evidence. Use the existing checks and run focused verification where it can change the verdict. Follow required project checks.
`

const executorScopePolicy = `Use the task, earlier answers, and existing code to resolve routine choices. Ask one specific question only for a material decision still unresolved after checking the relevant path and prior answers. Fix material findings within the task. When review finds a problem in your own extra changes, first remove those changes. If a credible blocker needs a decision outside the approved scope, ask before editing adjacent systems. Run focused checks and follow project test requirements.
`

func reviewTargetInstructions(j Job, baseBranch string) string {
	if !j.External && j.Head != "" && j.DraftSHA != "" && j.Head != j.DraftSHA {
		for _, reply := range j.Clarifications {
			if reply.Origin == "human-review" {
				return fmt.Sprintf(`FOLLOW-UP REVIEW SCOPE
Compare draft %s with the published commit %s using read-only git show in /review-input/context/branches.git. Review the latest feedback and the direct effects of the current changes. Use the full diff against %s to verify removal of explicitly rejected earlier edits. System safety rules apply throughout.
`, j.DraftSHA, j.Head, baseBranch)
			}
		}
	}
	return "Review changes against the base branch " + baseBranch + " for correctness, security, task requirements, and regressions.\n"
}

func reviewChangedFiles(files []string) string {
	b, _ := json.Marshal(files)
	return "\nTrusted publisher list of files changed by the full branch: " + string(b) + ". Use the review scope above to decide which changes to assess.\n"
}

func correctionReviewInstructions(findings []string, base string) string {
	if len(findings) == 0 {
		return ""
	}
	b, _ := json.Marshal(findings)
	scope := "\nFindings to verify on this review: " + string(b) + "\n"
	if base == "" {
		return scope + "Verify these findings and the direct effects of the corrections using the current diff.\n"
	}
	return scope + fmt.Sprintf("Start with /review-input/corrections.patch from checkpoint %s. Verify the prior findings and the direct effects of the corrections. A new blocker needs concrete evidence under the review scope above. Reopen resolved issues only with new evidence.\n", base)
}
