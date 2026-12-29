echo "here: $(q version | head -1)  host: $(d onlybash version | head -1)"
q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null; q remote test gpu | tail -6 | head -3
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo"}' | cut -c1-120; sleep 2
q msg --wait gpu:demo a message | tail -1; q -p --permission-mode bypassPermissions 'tool: send_message {"to":"gpu:demo","message":"over there"}' | cut -c1-200
att a gpu:demo; s 'from the terminal'; sleep 4; t capture-pane -p -t a | grep -c 'You said: from the terminal'
docker exec $N ip link set eth0 down; s 'run: echo once >> ran.txt'; sleep 34; docker exec $N ip link set eth0 up; sleep 14; t capture-pane -p -t a | grep -v '^ *$' | tail -14; echo "carried out: $(d cat proj/ran.txt | wc -l)"
