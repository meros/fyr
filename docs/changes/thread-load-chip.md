# V0.thread-load-chip: every inbox row whose CLI runs shows its CPU and memory, not only a working row's CPU

→ V0.80, V0.row-calm.

Before this change, a row showed its CPU ("2.6 cores") only while the thread worked. Its memory was shown nowhere, so the owner could not see which thread held the host's memory. The load already counts both for every thread with a cgroup (`threads[].cpu` and `threads[].memory` in `/api/load`). The row now shows both, in the CPU reading's place among the chips:

- **Working:** "2.6 cores · 3.1 GB". The CPU is in the hot colour from 2 cores, as before. On the desktop, a small bar before it shows the CPU's share of the host's cores. The bar is green under 1 core, the beam colour from 1 core and red from 2 cores.
- **Resting:** a thread that does not work but whose CLI still runs shows its memory only ("380 MB"), in the fainter ink. A thread with no CLI has no entry in the load, so it shows nothing.
- **Undeclared heavy work:** a row with undeclared heavy work (V0.164) shows no chip, as before. Its line already says its use.

- **A narrow row:** the line keeps its 180 px of text before the chips move to a line of their own (V0.tight-cards). So a working row narrower than 460 px (the default desktop list, the phone) shows its CPU alone, as before, without memory or bar. A wider list shows both. A resting row's memory is short and always shows.

Memory under 1 GB is written in MB, and from 1 GB in GB with one decimal.

The phone shows the same chip without the bar, because its row has no room beside the chips (360 px). Its working rows are under 460 px, so they show the CPU alone.

The chip appears and updates by itself on each load poll. It sits in the row's chip line, takes no focus and does not change the field the owner types in.
