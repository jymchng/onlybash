q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
SP(){ q -p --permission-mode bypassPermissions "tool: spawn_session {\"prompt\":\"$2\",\"host\":\"gpu\",\"name\":\"$1\"}" | cut -c1-260; }
SP demo 'hello from here' >/dev/null; sleep 2; att a gpu:demo; att b gpu:demo 2>/dev/null
s 'from terminal one' a; sleep 4; see "terminal one"; see "terminal two" b
echo "== the host's daemon is killed in a turn"
s 'wait: 25 a turn that is cut' a; sleep 4; d pkill -9 -f 'onlybash server'; sleep 5; see "killed 5 s ago"; sleep 25; see "killed 30 s ago"
s 'after the crash' a; sleep 8; see "next prompt" ; q session list | grep gpu | cut -c1-110; grep -c 'after the crash' $D/req
