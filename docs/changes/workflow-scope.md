# V0.workflow-scope: a merge Fyr's gh login cannot do is never a Merge button; the card links the PR on GitHub

→ V0.112, V0.136, V0.102, 5.10. *Amends 5.10 (the merge's Gate).* (#890)

GitHub refuses a merge of a PR that adds, changes, removes or renames a file under `.github/workflows/` when the OAuth login that merges it lacks the `workflow` scope ("refusing to allow an OAuth App to create or update workflow … without `workflow` scope"). Fyr never compared its login's scopes with a PR's files, so such a PR got a green merge card whose press always failed; the agent then asked the owner how to merge it, and the owner merged it on GitHub. Three times in one morning.

(1) **Reads.** The poller reads the login's scopes once, from the `X-OAuth-Scopes` header of `gh api -i user`, and keeps them an hour (`ScopeRecheck`; the owner may run `gh auth refresh -s workflow` meanwhile); a failed read waits 10 minutes. Only when the scopes lack `workflow` does it read an open PR's file paths (`gh api --paginate repos/{repo}/pulls/{n}/files`, the file names and a rename's old name), once per head. A login with `workflow` costs one read an hour and no file reads.

(2) **A token with no scopes to read.** A fine-grained token's or a GitHub App's answers carry no `X-OAuth-Scopes` header. Fyr cannot tell, and does not hold a merge on a guess: the card shows Merge. When GitHub then refuses a merge for the scope, Fyr learns it from the refusal and holds every later such PR until the host restarts. A classic token whose header is empty has no scopes, so it lacks `workflow`.

(3) **The snapshot.** Such a PR's snapshot carries `missingScope: "workflow"`.

(4) **Fyr's merge never runs.** The merge's Gate (V0.112) refuses it: "Fyr's gh login lacks the workflow scope, which GitHub needs to merge a PR that edits .github/workflows/: merge it on GitHub". The Gate stops every way to Fyr's merge: the owner's yes to the ask, a press of the change's Merge or the PR tab's Merge…, and auto-merge (V0.102), which never approves it. Before gh runs, the runner checks again with the same cached reads.

(5) **The owner's decision stays on the card.** The agent's merge ask still opens when the PR is green (V0.136). It is the owner's to decide, and closing it would only make the agent ask again in words. The card shows **Merge on GitHub**, a link to the PR, where Merge stood, with the reason under it, and keeps Not yet and Change…. On the desktop the decision card's `1` does nothing (no Merge to run), and the change card's need strip shows the same link for an ask or a Ready PR. The phone's card shows the same link as a tile; the bottom bar sends only Not yet or Change…. The inbox row shows no Merge for such a PR. Desktop and phone read the same `web/src/workflow-scope.ts` and `approvalView`.

(6) **Not done.** Fyr never merges as admin and never widens its own token. The link is the owner's own press on GitHub; a merge there lands, the PR is no longer open, and the ask closes as void (0024 §5).

(7) **A refused merge.** When GitHub refuses a merge for the scope anyway (case 2), the agent hears the next step: nothing to fix in the PR and nothing to ask again; the owner merges it on GitHub.

**No interruption (U26).** The link replaces the button only when the poller's read changes the PR. That read comes in like any other: it takes no focus, opens nothing and changes no key while the owner types. The `1` key is a no-op on such a card, not a different action.

Tests: `TestNoWorkflowScopeNeverRunsFyrsMerge`, `TestRefusedForWorkflowScopeNamesGitHub` (internal/core); `TestFetchMarksWorkflowPRWithoutTheScope`, `TestMergeLearnsTheScopeFromGitHubsRefusal` (internal/github); `web/test/workflow-scope.test.ts`.
