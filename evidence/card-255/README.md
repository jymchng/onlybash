# Card #255: the TUI after its model is no longer copied

Commit cad90a7e, with a stand-in model, at 100 and at 60 columns. Typed:
`run: echo one`, `/`, `/permissions`, `/changelog`; then the window went to 60
columns and the last two were typed again.

The same walk (31 screens) ran on b0e06b89, before the change. Every screen was
the same with its colours, but for the ids and ports in `/status`; so there is
one set here. `/changelog` reads the packed copy.
