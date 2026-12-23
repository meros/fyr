# Fyr's docs: the reading order

1. **[`CONCEPTS.md`](CONCEPTS.md)**: the ideas Fyr runs on (thread, ask, claim, sections, delivery, Change, Project, Goal), as built, about two pages. Start here.
2. **[`SPEC.md`](SPEC.md)**: the rules. Read section 0 (purpose), then the section a concept points to. Sections 3, 5, 6.2a, 7 and 13 state the model as built; parts marked **Post-v1** or **superseded** are the design the spec started from. The table in 0.5 is the change log of V0.1 to V0.213, closed; skip it unless a citation sends you there.
3. **[`INFORMATION.md`](INFORMATION.md)**: what the owner sees in each situation, and at what level everything a model says reaches them. Read it before you add or change anything the owner reads.
4. **[`changes/`](changes/README.md)**: the change log after V0.213, one file per change, cited as `V0.<name>`. A change note says why a rule changed; the spec section it names states the rule now.
5. **[`decisions/`](decisions/README.md)**: the owner's decisions, why Fyr is the way it is. A decision's status line says whether it still stands.
6. **[`PROCESS.md`](PROCESS.md)**: how Fyr is built: spec, red test, code. **[`../CLAUDE.md`](../CLAUDE.md)**: the rules for agents in this repository.
7. **[`API-v0.md`](API-v0.md)**: the HTTP API between `fyrd` and the web client.
8. **[`INSTALL.md`](INSTALL.md)**, **[`HOST-SETUP.md`](HOST-SETUP.md)**: running Fyr.
9. **[`PLAN.md`](PLAN.md)**: milestone definitions and exit criteria. Status lives in GitHub milestones and issues.

When a doc and the code disagree, the code shows what runs and the spec says what should: fix one of them in a change, and say which in its note.
