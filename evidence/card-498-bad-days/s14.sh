q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo"}' >/dev/null; sleep 1
att a gpu:demo; docker exec $N ip link set eth0 down; s 'run: echo once >> ran.txt'; sleep 36; see "prompt without an answer"; t send-keys -t a Escape; sleep 2; see "given up"
docker exec $N ip link set eth0 up; sleep 15; s 'wait: 30 long work'; sleep 4; docker exec $N ip link set eth0 down; sleep 66; see "network away in a turn"; docker exec $N ip link set eth0 up; sleep 15; see "back"
t send-keys -t a BTab; sleep 1; s 'run: touch second.txt'; sleep 5; docker exec $N ip link set eth0 down; sleep 1; t send-keys -t a Enter; sleep 16; see "answer without a confirmation"; docker exec $N ip link set eth0 up; sleep 15; see "answer arrived"; d ls proj; d cat proj/ran.txt | wc -l
