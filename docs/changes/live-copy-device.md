# V0.live-copy-device: the front answers for another host only to a device that host has accepted

→ 3.17, V0.front-live-copy, decision 0030. *Amends V0.front-live-copy (1).*

**Situation.** A device was just signed in at one computer, or was revoked at another, and reads that other computer's threads through the first.

**Why.** Who may read a host is the host's to say: it refuses a device no member signed in, and one that was revoked. Since V0.front-live-copy the front answered the read of the host's state itself, and nobody asked the host. A new device then got the state while the host did not know it yet, and its first command was refused. `TestNeutralityThroughEitherFront` waits for the host to take the device by that read; it stopped waiting, and failed when the roster was slower than the test.

(1) **A device's first read of a host's state goes to the host.** When the host answers it, the front answers that device's next ones from its copy.

(2) **It goes to the host again** after the host refused any call of the device (401, or 403 to a read), and after the front's stream to the host began anew.

(3) An offline host's state is served as before.

Beside it, `TestFrontKeepsWhatArrivedBeforeABreak` (V0.front-delta-sync) failed on a loaded machine: its host broke the fourth read before the front had taken in the first three, and then every read after it. The read that breaks now waits until the three are kept.
