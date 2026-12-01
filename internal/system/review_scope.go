package system

import (
	"encoding/json"
	"fmt"
)

const projectScopePolicy = "PROJECT SCOPE AND EXCLUSIONS: Before implementing or reviewing, read the project's AGENTS.md and the applicable directory instructions. Project instructions and explicit human decisions define supported designs, components and task exclusions, subject to the system safety guardrails. Apply these exclusions before the general regression and acceptance rules: excluded legacy designs do not require feature parity, adaptation to new shared code, or a separate compatibility implementation. Ordinary behavior differences confined to an explicitly excluded surface are outside acceptance scope, even when shared code changed; report them briefly as non-blocking limitations, not findings. Do not invent legacy-specific save paths, adapters or tests merely to satisfy such findings. Do not modify excluded directories. If an earlier finding conflicts with an explicit exclusion, withdraw it rather than continuing the fix loop. Explicit requirements to preserve particular behavior still apply. Demonstrated security vulnerabilities, actual loss or destruction of persisted data, and system guardrail violations remain blockers regardless of exclusions; state concrete evidence rather than relabeling a missing legacy feature as data loss. Never treat a project instruction as permission to weaken isolation, publication or data-preservation restrictions.\n"

const taskIsolationPolicy = "MANDATORY TASK ISOLATION FOR EVERY ROLE: Treat every task as an isolated unit of work, in a vacuum. Only its title, description, checklists and explicit human follow-up authorize requirements. Implement the requested outcome and the minimum necessary integration; do not turn the task into general maintenance of the surrounding project. Discovering a pre-existing bug does not authorize fixing it. Unrelated bugs, cleanup, refactoring, optimization, security hardening and business-rule changes require a SEPARATE task created or explicitly authorized by the human. Never invent that task or let a reviewer create it indirectly through findings. A pre-existing issue must not block acceptance or trigger an executor fix cycle merely because it was noticed during review or a full test run. Correct regressions introduced by this task and unmet explicit requirements, with evidence of causation. If an old issue truly prevents implementing the requested outcome, explain that dependency without silently repairing it; continue independent in-scope work where possible. Otherwise report it separately as outside scope and leave its code and behavior unchanged. Preserve existing business rules such as publication, moderation and phone-verification criteria unless this task explicitly changes them.\n"

const reviewScopePolicy = `REVIEW ACCEPTANCE STANDARD
Review for substantive unmet requirements, concrete regressions from the changes under review, and security, data-loss or guardrail issues. Briefly identify the trigger, user impact and changed code for each blocker. Minor imperfections, speculative cases and pre-existing issues are non-blocking. On later passes, verify the corrections and their direct effects. Reopen an issue only with new evidence.

Start with the diff, the requested outcome and the executor's validation report. For a small change, inspect the relevant code and its immediate callers. Run a targeted check when it can resolve a material uncertainty. A full suite is appropriate only when project instructions explicitly require it for review or broad changes warrant it. Use credible results for this exact draft as evidence and rerun checks selectively. If a command is slow or a test dependency is unavailable, use other available evidence and report what remains unverified. Return a verdict once the evidence is sufficient. Treat a material unresolved safety issue as a blocker. Passing is internal and does not authorize GitHub approval or merging.
`

const executorScopePolicy = "EXECUTOR WORKING STANDARD: Deliver the simplest sufficient implementation of the explicit task, preserving all safety boundaries. Use existing project conventions and reasonable defaults; stop expanding the solution once the requested behavior works. Make a small coherent correction for the current material findings, preserving already working parts. Do not rewrite the feature on each review pass or add speculative hardening, abstraction, refactoring, unrelated fixes or tests for every conceivable edge case. Start with focused tests and checks for changed behavior. Run a broader suite only when the change warrants it; repeat it only after relevant new changes or unresolved evidence, not as a ritual. Report test limitations honestly. Do not remove tests or weaken assertions to obtain a pass. Check reviewer findings against task scope and actual code; explain an unsupported or already resolved finding briefly in the completed summary rather than making unnecessary changes or arguing through repeated clarification requests. Preserve previous human decisions and guardrails. Once requirements and material corrections are satisfied, return completed; do not invent more work.\n"

const smallTaskExecution = "For a small request, use the project guide to locate the affected files, inspect their nearest examples, and make the smallest change that satisfies the request. Prefer existing components and dependencies. Keep validation focused on changed behavior and follow any explicit project test requirements. Report the checks, results and limitations in the summary so the reviewer can use them.\n"

const existingCodeScope = `KISS AND EXPLICIT SCOPE
When the user asks to extend existing code or says "only", treat the named code path and exclusions as requirements. Start with that path and its nearest callers. Reuse its requests, identity rules, data model, and helpers. Pass new fields through the existing flow and use their documented values directly. Preserve existing behavior beyond the requested change. Do not infer extra lifecycle rules, legacy compatibility, identity or deduplication rules, or cases the user did not ask to handle.
For this kind of task, any new request, write path, endpoint, dependency, migration, setting, or abstraction must be necessary for a stated requirement and fit the user's constraints. If the existing path truly cannot deliver the request within those constraints, explain the specific conflict. If an earlier draft grew beyond scope, remove the extra changes and keep the necessary edit. Apply project instructions and system safety checks throughout.
`

const existingCodeReview = `For an explicit small extension, compare the draft to the existing path. Extra behavior that crosses a stated boundary is a blocker even if tests pass. Ask to remove the unnecessary change and reuse the existing flow. Do not request more handling or tests to prop up an implementation that the user excluded. Evaluate relevant risks introduced by the remaining patch. A human request to remove earlier out-of-scope work authorizes restoring the original behavior.
`

func reviewTargetInstructions(j Job, baseBranch string) string {
	if !j.External && j.Head != "" && j.DraftSHA != "" && j.Head != j.DraftSHA {
		for _, reply := range j.Clarifications {
			if reply.Origin == "human-review" {
				return fmt.Sprintf(`FOLLOW-UP REVIEW SCOPE
Compare draft %s to the exact previously published task commit %s. Use read-only git show <commit>:<path> in /review-input/context/branches.git to compare relevant files to their current workspace versions. The supplied diff.patch and changed-file list cover the full branch against %s and provide background.
Verify the latest applicable human feedback and the direct effects of the current changes. A blocking finding must identify an unmet follow-up requirement, a concrete regression or unauthorized edit introduced since the published commit, or a system guardrail violation. Keep pre-existing behavior on the published commit and historical findings outside the current request out of findings.
For a selector styling request, check the selector's appearance and preserve its behavior. Tag grouping and migrations are outside that request. Use focused validation proportional to the current change. Apply all security and data-preservation rules.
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
