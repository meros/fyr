# V0.link-wake: two hosts link again at once when the network returns or someone looks

→ 3.17, decision 0030 Amendment 1, V0.front-relink. *Amends the wait between dials of a member that has no link.*

**Situation.** The link between two hosts broke: a laptop slept or changed its network, or the road between them was gone for a moment. The owner opens the phone, which shows threads of both.

**Why.** Each failed dial doubled the wait before the next, up to five minutes, and nothing ended a wait early. A link that was away for ten seconds stayed away for up to twice that, one that was away for minutes for up to five more. When the link was back, the front could still be in a wait of its own, up to 15 s.

(1) **A lost link is dialled quickly for its first minute:** at most 2 s between tries (spread as before). Then the waits grow to five minutes as they did.

(2) **A change of this computer's network ends the wait** and starts that minute again: it got an address it did not have, or its clock shows that it slept. Fyr looks at its own addresses and clock each 5 s; that sends nothing.

(3) **So does a client that opens its stream** while a host has no link: someone looks. At most once in 5 s, and the waits start from the shortest again, with no quick minute.

(4) **The front reads a host as soon as its link is up,** not at its own next try.

(5) **After a change of the network a link that is up must answer** a ping in 10 s. It is closed only when nothing at all was read from it meanwhile: a slow link that still delivers stays.

(6) **The log says why a link ended** and how long it was up.

Phones and other clients do nothing new: the dials are between hosts.
