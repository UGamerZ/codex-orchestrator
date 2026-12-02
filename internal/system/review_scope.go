package system

import (
	"encoding/json"
	"fmt"
)

const projectScopePolicy = "PROJECT SCOPE AND EXCLUSIONS: Before implementing or reviewing, read the project's AGENTS.md and the applicable directory instructions. Project instructions and explicit human decisions define supported designs, components and task exclusions, subject to the system safety guardrails. Apply these exclusions before the general regression and acceptance rules: excluded legacy designs do not require feature parity, adaptation to new shared code, or a separate compatibility implementation. Ordinary behavior differences confined to an explicitly excluded surface are outside acceptance scope, even when shared code changed; report them briefly as non-blocking limitations, not findings. Do not invent legacy-specific save paths, adapters or tests merely to satisfy such findings. Do not modify excluded directories. If an earlier finding conflicts with an explicit exclusion, withdraw it rather than continuing the fix loop. Explicit requirements to preserve particular behavior still apply. Demonstrated security vulnerabilities, actual loss or destruction of persisted data, and system guardrail violations remain blockers regardless of exclusions; state concrete evidence rather than relabeling a missing legacy feature as data loss. Never treat a project instruction as permission to weaken isolation, publication or data-preservation restrictions.\n"

const taskIsolationPolicy = "MANDATORY TASK ISOLATION FOR EVERY ROLE: Treat every task as an isolated unit of work, in a vacuum. Only its title, description, checklists and explicit human follow-up authorize requirements. Implement the requested outcome and the minimum necessary integration; do not turn the task into general maintenance of the surrounding project. Discovering a pre-existing bug does not authorize fixing it. Unrelated bugs, cleanup, refactoring, optimization, security hardening and business-rule changes require a SEPARATE task created or explicitly authorized by the human. Never invent that task or let a reviewer create it indirectly through findings. A pre-existing issue must not block acceptance or trigger an executor fix cycle merely because it was noticed during review or a full test run. Correct regressions introduced by this task and unmet explicit requirements, with evidence of causation. If an old issue truly prevents implementing the requested outcome, explain that dependency without silently repairing it; continue independent in-scope work where possible. Otherwise report it separately as outside scope and leave its code and behavior unchanged. Preserve existing business rules such as publication, moderation and phone-verification criteria unless this task explicitly changes them.\n"

const engineeringJudgment = `ENGINEERING JUDGMENT
Read the whole task, including the latest human feedback. Identify the requested outcome, the constraints, and the behavior that should stay the same. Apply the intent in ordinary language and use the project's conventions for implementation choices the human leaves open.

Use the simplest solution that satisfies the task and fits the codebase (KISS). Start with the relevant path and nearby examples. Reuse suitable code, interfaces, and dependencies. Keep a direct change local when practical. Add a layer, a dependency, or a wider change only when it solves a concrete problem within the task. Preserve existing behavior beyond the requested outcome and handle the relevant cases the project supports. Use validation that matches the actual risk of the change. Follow project instructions and system safety rules throughout.

Locate the exact code the human refers to. Distinguish the caller, the operation it invokes, and the behavior of any external system. Verify that distinction in the code and use it to determine which layer owns the change.

Keep established shared helpers and their contracts intact when the task can be implemented at the affected call site. A change to a shared helper needs a concrete task requirement or a safety issue introduced by the task that cannot be addressed locally. Verify that need in the code and check the effect on existing callers.

Judge edge cases by how they can arise in supported workflows and what happens if they do. A reproduction with stubs or forced timing shows what the code does under those conditions. Consider whether those conditions can occur together in practice. An unlikely timing window with limited, reversible impact is an optional limitation unless it violates an explicit requirement. Keep credible security issues, data loss, and system guardrail violations blocking even when rare.
`

const reviewScopePolicy = `REVIEW ACCEPTANCE STANDARD
Check that the patch satisfies the human's intent and constraints. Block substantive unmet requirements, material regressions introduced by the patch, material changes outside scope, and security, data-loss or guardrail issues. For each blocker state the evidence, the conditions under which it occurs, and the practical impact. Resolve proportionality yourself. Put low-impact limitations in the summary and pass when only those remain. If an unnecessary part of the solution causes a problem, ask to simplify or remove it. Keep style preferences, speculative cases and pre-existing issues out of blocking findings. On later passes, verify the corrections and their direct effects. Reopen an issue only with new evidence.

Start with the diff, the requested outcome and the executor's validation report. For a small change, inspect the relevant code and its immediate callers. Run a targeted check when it can resolve a material uncertainty. A full suite is appropriate only when project instructions explicitly require it for review or broad changes warrant it. Use credible results for this exact draft as evidence and rerun checks selectively. If a command is slow or a test dependency is unavailable, use other available evidence and report what remains unverified. Return a verdict once the evidence is sufficient. Treat a material unresolved safety issue as a blocker. Passing is internal and does not authorize GitHub approval or merging.

For a new caller of an existing operation, check when it calls, which record and arguments it uses, and how it handles the operation's result. Check that the existing operation keeps its protections. Require side effects from another caller only when the task or the operation's contract calls for them. For an external contract to be implemented separately, review the local client and the requested documentation, using a stub when testing.
`

const executorScopePolicy = `EXECUTOR WORKING STANDARD
If the human's implementation instructions are unclear, check their prior answers and trace the relevant code and callers. If you still cannot tell which behavior, operation, or component they intend, return status=question before editing that part of the code, even if you could implement a plausible guess. Ask one concrete question that distinguishes the plausible interpretations and briefly say what you found in the code. Use project conventions for routine implementation choices the human has left open.

Use the project guide to find the affected code, then check the actual implementation. Apply the same materiality standard to reviewer findings before editing. Address material findings that agree with the task and are supported by the code. Briefly explain in the summary if a finding describes an unlikely, low-impact case that does not warrant a change. Keep working parts and remove earlier changes that went beyond the task. When a finding conflicts with the human's instructions, follow the human's instructions and briefly explain the conflict in your summary.

When asked to automate an existing operation, add the condition and call the specified method directly. Keep the operation and its current callers intact unless a change to them is needed by the task. Do not copy hooks from an HTTP adapter or invent a parallel implementation. If the operation rejects a case the human explicitly needs, surface that concrete conflict before changing its behavior or bypassing a protection. When the human assigns external implementation separately, write the local integration against the agreed contract and document it as requested.

Start with focused checks for the changed behavior and follow explicit project test requirements. Run broader checks when the change warrants them. Preserve meaningful assertions. Report what you checked, the results and any limitations so the reviewer can use that evidence. Return completed when the requested outcome and material corrections are satisfied.
`

func reviewTargetInstructions(j Job, baseBranch string) string {
	if !j.External && j.Head != "" && j.DraftSHA != "" && j.Head != j.DraftSHA {
		for _, reply := range j.Clarifications {
			if reply.Origin == "human-review" {
				return fmt.Sprintf(`FOLLOW-UP REVIEW SCOPE
Compare draft %s to the exact previously published task commit %s. Use read-only git show <commit>:<path> in /review-input/context/branches.git to compare relevant files to their current workspace versions. The supplied diff.patch and changed-file list cover the full branch against %s and provide background.
Verify the latest applicable human feedback and the direct effects of the current changes. A blocking finding must identify an unmet follow-up requirement, a material regression or unauthorized edit introduced since the published commit, or a system guardrail violation. Keep pre-existing behavior on the published commit and historical findings outside the current request out of findings.
If the human asks to remove earlier work outside scope, verify that correction against the base branch using the full diff for the affected files. Carrying the explicitly rejected change forward is an unmet follow-up requirement. Use focused validation proportional to the current change. Apply all security and data-preservation rules.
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
