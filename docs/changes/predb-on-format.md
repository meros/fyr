# V0.predb-on-format: an update keeps a full copy of the database only when the new build changes its format

→ 5.10, V0.13 (3), V0.126 (2) and (7), V0.front-cache-split (4). *Amends when `pre.db` is written.*

**Why.** Every update wrote the whole database to `builds/<id>/pre.db` before the switch. On a host whose database is some GB that is most of what an update writes, and several updates can come in a day. The owner chose to keep the copy only where it is needed: when the new build changes the database's format, so that an older build may not read it.

(1) **How Fyr knows.** The smoke test opens a copy of the database with the new build, which changes that copy as it will change the real one. Fyr then compares the two: the schema version, the tables and the indexes. The same: no `pre.db`. Different, or not known (a local build that ran its tests instead of the smoke test, or a copy that cannot be read): `pre.db` is written as before.

(2) **What is given up.** After an update that keeps the format there is no fresh full copy. The launcher's rollback never used one: it starts the previous build on the same database. A build that damages records without changing the format can no longer be undone from `pre.db`.
