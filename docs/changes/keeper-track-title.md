# V0.keeper-track-title: a track is named after its newest open thread, and a thread an agent starts is a goal of its own

→ decision 0044 (amended 2026-11-28), V0.keeper-tracks, V0.keeper-now. *Amends V0.keeper-tracks (1), V0.keeper-now (3) and V0.keeper-return-cards (5).*

In real use Keeper's Now card showed a goal under the title of a settled experiment while the work in it was a different, running thread. The experiment's thread had started a spec thread (thread_new), and the spec thread had started the build. The ↳ parent joined all three into one track, and the track took its oldest thread's title.

(1) **The name.** `core.trackTitle`: the change group when a change has one, else the title of the newest thread of the track that is not settled, else the oldest thread's. The track's id stays `tr_` and its oldest thread's id, so it keeps its place and the owner's rename (keyed by that id) holds.

(2) **The ↳ parent joins no track.** Every parent link is an agent's thread_new, which the playbook keeps for a separate topic, so the link says "started from", not "same goal". A follow-up of the same goal joins through its change's `group` or `after`, a shared feature branch or a shared change record, as before; thread_new's description tells the agent so. The same holds for Your move's contexts on both fronts (`web/src/keeper.ts` `contextKeys`, V0.keeper-return-cards (5)): a ↳ child's row no longer sits with its parent's. The link still shows where it means something: the inbox's ↳ mark, a return card's "↳ It started …" and "↳ Started by …", and an approval's context. The owner's join puts a thread back.
