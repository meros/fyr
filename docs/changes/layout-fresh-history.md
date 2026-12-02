# V0.layout-fresh-history: each layout-test job starts with a history of one entry

→ amends V0.145's test (its own reset of the history is now the harness's).

A phone check of V0.125 ("the badge after Trust") failed once in CI on a PR that changed no web code: after Trust, the test goes Back twice from the host's page to the Settings nav, and the nav was not there. Run alone, and 32 copies under 4× and 8× CPU throttling, it passed every time. It failed in 1 of 2 full layout runs beside busy loops on half the cores, and in 3 to 4 of 12 copies per run once the section ran several times in one run.

A record of every `pushState`, `replaceState`, Back and `popstate`, kept in `sessionStorage` from the start of each document, showed what happened:

1. The page seeds its history right: Inbox, Settings, Hosts, the host's page, all in one document. The first Back lands on Hosts in that document.
2. The second Back did not land on Settings. Chrome loaded an older document (navigation type `back_forward`): the Hosts entry of the step before, three entries back. That page has neither the mock's second host nor its trust, so the nav was never drawn and the soft wait ran out.
3. `history.length` was 50 in every document of the job. A worker keeps its tab from job to job (one window per job costs Chrome more than the job), and `resetTab` went to `about:blank` and cleared the origin's storage, but not the tab's history. Chrome keeps at most 50 entries, so every tab soon sat at the cap and every push dropped the oldest entry (one seed showed the length go from 50 to 49 and back). A Back that the page asks for while entries are dropped can land on the wrong one, and how often depends on timing. So the failure showed only under load.

The fix is in the harness, not in the app or the check: `resetTab` now also calls `Page.resetNavigationHistory`, so each job starts with the one entry it is on and stays far below the cap. V0.145 did the same reset inside its own section for the same reason (its entries did not add up at the cap); that reset is now the harness's, and the section's is removed. No wait was raised and no sleep was added.
