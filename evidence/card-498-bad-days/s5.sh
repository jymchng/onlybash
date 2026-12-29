sed -i "s# HostName .*# HostName 127.0.0.1\n Port 21999#" $D/ssh_config; python3 -I $T/slow.py 21999 $H 22 & SL=$!; sleep 2
A=$(now); q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null; q remote test gpu | tail -3; took $A "remote test"
A=$(now); W=170 q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello","host":"gpu","name":"demo"}' | cut -c1-260; took $A spawn
A=$(now); W=100 q msg --wait gpu:demo one message; took $A "msg --wait"; grep -c 'one message' $D/req
d onlybash session list | cut -c1-90; kill $SL
