# V0.stop-after-send: a send never turns into a Stop the owner did not mean

→ amends U15 (the composer) and the phone composer of V0.128; desktop and phone alike.

**What happened.** The owner sent a steer to a running thread; 2.6 s later a `thread.interrupt` came from the same front, the run ended as interrupted, and the owner typed "continue". Fyr sent nothing by itself: the Stop came from a control in the client. In the event log, 9 Stops came within 6 s after a send on the same thread; some were meant, at least one was not. The log could not tell which control sent them. Two paths could do it:

- On the phone, Stop took Send's place as soon as the field was empty, so as soon as a send cleared it. A second tap on Send (a double tap, or a tap while the first one seemed slow) landed on Stop.
- On the desktop, Esc in the field leaves it and Esc again within 800 ms stops the run. Esc right after Enter is a common reflex to leave the field.

**The rule.**

1. For 4 s after a send from the composer is taken, Stop is held on that thread: on the phone, Send stays in its place (off, since the field is empty) and Stop takes it only after the hold; on the desktop, the Stop button is off with the reason "Just sent: Stop comes back in a moment", and Esc does not stop the run (it does what it does when no run goes on). Stop from the thread's menu (V0.31) is not held: that is two deliberate presses.
2. Each Stop from a control says which one in its args, as `via`: `composer` (the desktop's Stop button), `phone` (the phone's Stop in Send's place), `esc` (Esc in the thread or Esc Esc from the field). The event log keeps the args, so a Stop that comes right after a send can be read back to its control. A Stop without `via` came from the menu or an older client.

**Why 4 s.** The unmeant Stop came 2.6 s after its send; a deliberate Stop after a send that the owner regrets reads the message first. 4 s covers a slow second tap and costs at most 4 s of a run the owner wants stopped.

**While the owner types.** Nothing new appears; the hold only keeps Send where the owner's thumb is, and changes no field or focus (U26).
