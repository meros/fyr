# V0.attach-thumb-contain: an attachment chip's thumbnail shows the whole image

→ SPEC V0.18 (attachments).

The 40 px thumbnail on a chip in the composer used `object-fit: cover`, so it kept only the middle square of the image. A wide screenshot of text (about 1400×560) then showed a crop shrunk about 14 times, where lines of text turn into grey stripes and the image looks warped. The thumbnail now uses `object-fit: contain`: the whole image, scaled down and letterboxed on the sunken background. Desktop and phone share the `.att-th` rule. A sent message's 96 px tiles are unchanged; they open the viewer.
