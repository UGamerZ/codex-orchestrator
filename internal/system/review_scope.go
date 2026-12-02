package system

import (
	"encoding/json"
	"fmt"
)

const projectScopePolicy = `Read AGENTS.md and applicable directory rules. Honor exclusions even when shared code affects them. Do not edit excluded surfaces or require feature parity there. Security, data preservation and system guardrails still apply.
`

const taskIsolationPolicy = `Use the task and latest human feedback as your scope. Preserve existing behavior and business rules elsewhere. Leave unrelated bugs, cleanup and improvements to separate tasks.
`

const engineeringJudgment = `Use the simplest local change that meets the task. Trace the named operation and reuse existing patterns. Keep shared helpers and other callers intact unless a specific requirement or safety issue needs a shared change. Keep external implementation outside the task when only a local client and contract are requested.

Assess real preconditions and impact. A synthetic reproduction alone does not make an unlikely, low-impact and reversible edge case blocking. Explicit requirements, credible security issues, data loss and guardrail violations still block.
`

const reviewScopePolicy = `Review the exact diff and relevant callers against the task. Block unmet requirements, material introduced regressions or scope changes, and safety violations. Give the location, evidence, real preconditions and impact. Check a new caller's condition, target, arguments, result handling and existing protections. Keep low-impact limitations in the summary. On repeat review, check the fixes and their direct effects. Credit reliable checks for this draft. Run focused checks only where they can change the verdict. Run full suites when explicitly required or warranted by broad changes.
`

const executorScopePolicy = `Check the task, previous answers and relevant code before asking about implementation. If the intended behavior, method or component is still materially ambiguous, ask one specific question before editing it. Resolve routine choices yourself. To automate an existing operation, call it directly and preserve its protections. Fix only material, in-scope findings. Explain skipped findings briefly. Run focused tests for the changed behavior and follow explicit project test requirements. Report results and limitations.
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
