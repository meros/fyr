# V0.layout-unfile-race: the layout test waits for the thread's new project before it reads it

No rule change. A test only.

**Why.** The V0.30 desktop section picks No project from the keyboard and then reads the project row in the header's details. It waited for the dialog to close and for the row to be there, but the dialog closes on the command's reply, and the changed thread arrives after it on the stream (30 ms later in the mock). On a busy runner the row was read in between and still showed the old project: "No project does not unfile the thread" with the chip `lasso-app`.

**The fix.** The section waits until the row says No project, then checks it. A thread that is never unfiled still fails the check, after the wait.

**Shown by** sending the mock's thread frame 300 ms late: the old check fails every time with CI's message, the new one passes.
