# V0.roster-diff: two hosts exchange the roster only where it differs

→ 3.17, V0.158, decision 0030 (the roster). *Amends how the roster's statements travel between two members. What a member accepts, and when a round runs, is the same.*

**Situation.** Two linked hosts on a slow or lossy network, with the owner on the phone waiting for a thread of the far one.

**Why.** Each minute, and at each link that came up, both hosts sent the other every statement they hold, though almost always nothing had changed. A roster in long use is hundreds of kB. On a slow link that is most of what the link can carry in the 15 s a round has: the round failed, and the threads waited behind it, just when a link had come back.

(1) **A hash first.** `POST /roster/diff` carries a hash of the ids of all statements the asker holds. When the answerer holds the same, that is all.

(2) **What is new here goes with that first request.** A host remembers which statements it and the peer both held after the last round. So a revoke still reaches the peer in one request.

(3) **Else each side gets what it lacks:** the asker sends the ids it holds, the answer has the statements it lacks and names the ids the answerer lacks, and a last request brings those.

(4) **A difference that stays** (one side does not accept a statement) is not sent again until either side changes.

(5) **An older peer** answers 404, and the whole lists are exchanged with `POST /roster` as before. An older peer that asks is answered as before. `GET /roster` and `POST /roster` stay.

Only a member may ask, as for `/roster`, and each statement is verified as before.
