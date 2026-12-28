# Events over OpenTelemetry (card #463)

The real program in tmux at 100 and 60 columns, with a stand-in model and a
small collector, both on 127.0.0.1, as in [card-463](../card-463/README.md).

| File | Shows |
| --- | --- |
| `01-events-turn-*` | a turn with a command, and doctor: metrics and events go out |
| `02-events-with-texts-*` | the same with `OTEL_LOG_USER_PROMPTS` and `OTEL_LOG_TOOL_DETAILS`: doctor says which texts are sent |
| `90-what-the-collector-got.txt` | both: first `<REDACTED>` and no command, then the texts; ids are shortened |
