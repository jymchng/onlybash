# hook.missed in the window and with run.
printf '{"enableHooks":true,"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"/no/such/program"},{"type":"command","command":"sleep 30","timeout":1}]}]}}\n' > "$D/managed.json"
for W in 100 60; do open; say "hello"; cap hook-missed; P=1 say "/exit"; done
run run run "hello"
