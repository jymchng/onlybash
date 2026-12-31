# resume.sh: a walk (WALK=resume): two turns, /btw, then the conversation is opened again in a new terminal.
key 'one @@[{"calls":[["bash",{"command":"echo hi"}]]},{"text":"first done","out":400}]'; waitfor "first done"
key '/btw how is it?'; waitfor "as asked"; $L send-keys -t w Escape; say "before"
$L send-keys -t w C-d; sleep .3; $L send-keys -t w C-d; sleep 1.5; S=$(shot | grep -o 'ses_[a-z0-9]*' | tail -1)
$L respawn-pane -k -t w "cd $D/repo && env -i PATH=/usr/bin:/bin TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/ob ONLYBASH_SOCKET_DIR=$D/s $EXTRA $BIN --permission-mode bypassPermissions --resume $S; sleep 1000"
waitfor "⏵⏵"; sleep 2; say "opened again"; usage 40
key 'two @@[{"text":"second done","out":300}]'; waitfor "second done"; say "one more turn"
echo "── onlybash session get"; ob session get $S </dev/null | tail -2
