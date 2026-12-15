# Manual development lifecycle

Until Agent Platform exists, Codex and the human developer perform project work through Git and OpenSpec. This process needs no running platform, n8n instance or operational scheduling database. It creates no fake runtime state.

1. Human selects or requests a capability from the [roadmap](../product/roadmap.yaml).
2. Codex loads only relevant context and adopts the requirements analyst role.
3. Codex researches external interfaces and analyzes impact when needed.
4. Codex adopts architect and iteration planner roles, then proposes the next numbered OpenSpec iteration (`NN-kebab-case`, or `NNa-kebab-case` when inserting before the next number).
5. Human reviews and approves the proposal before substantial implementation.
6. Codex adopts developer role and implements only the approved scope.
   As tasks complete, Codex updates the change's `changelog.md` with actual work, checks and limitations.
7. Deterministic validation runs through the Taskfile and independent CI when available.
8. A separate Codex session or subagent reviews the exact revision when available; disclose when independent context cannot be established.
9. Findings are corrected and reverified.
10. Proposed specs are synchronized and the numbered change is archived as `YYYY-MM-DD-NN-kebab-case` with its changelog under Git governance after implementation and review.
11. Human approves integration of the reviewed revision.
12. Roadmap delivery is reconciled from merged or verified evidence.
13. Lessons and audit findings are recorded when applicable.

Human approval is a Git review decision, not an agent assertion. OpenSpec skills supply the proposal, apply, sync and archive workflows. The [governance policy](policy.yaml) lists current manual controls and future enforcement.
