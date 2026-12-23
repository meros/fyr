# V0.stall-dismiss-all: the stall banner's × hides every stall up to the one it hid

*Amended by V0.owner-words: a stall also leaves the screens by itself after 30 minutes.*

→ SPEC 0.5 V0.147.

The banner remembered one dismissed stall (`host@time`) and showed the newest stall that was not it. With a stall on two hosts, × on the newest showed the other host's older one, and × on that one forgot the first, so it came back: the banner could not be dismissed. × now stores the shown stall's time, and the banner shows only a stall newer than that, on any host. A key stored before is read by its time. A new stall still shows, beside what the owner is doing, as before.
