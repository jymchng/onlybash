key 'one @@[{"calls":[["bash",{"command":"echo hi"}]]},{"text":"first done","out":400}]'; waitfor "first done"; say "a turn with a title" -v
key '/btw how is it?'; waitfor "as asked"; $L send-keys -t w Escape; say "/btw" -v
key '/recap'; sleep 3; say "/recap" -v
key 'two @@[{"calls":[["task",{"agent_id":"a","description":"a","input":"go @@[{\"text\":\"sub done\",\"out\":3000}]"}]]},{"text":"it waits"},{"text":"second done"}]'; waitfor "second done"; sleep 2; say "a subagent" -v
key '/goal be done @@[{"text":"third done","out":100}]'; sleep 6; say "/goal" -v
key '/compact'; sleep 4; say "/compact" -v
key 'four @@[{"text":"fourth done","out":100}]'; waitfor "fourth done"; say "after it"
usage 45; key /context; sleep 1.5; echo "── /context"; shot | tail -30; $L send-keys -t w Escape; sleep .5
key /status; sleep 1.5; echo "── /status"; shot | grep -i 'cost\|token\|budget\|context'; $L send-keys -t w Escape
$L send-keys -t w C-d; sleep .3; $L send-keys -t w C-d; sleep 1; echo "── the end"; shot | tail -8
echo "── onlybash usage"; ob usage </dev/null
