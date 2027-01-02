[[ "${D:-}" == /*/?* ]] || { echo "steps for bench.sh, not to be run alone" >&2; exit 2; } # without D every process would match below
q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo"}' >/dev/null; sleep 1
att a gpu:demo; tail_(){ echo "──── $1"; t capture-pane -p -t a | grep -v '^ *$' | tail -${2:-12}; }
t send-keys -t a BTab; sleep 1; t capture-pane -p -t a | tail -2
s 'run: touch asked.txt'; sleep 5; tail_ "permission" 16; t send-keys -t a Enter; sleep 4; tail_ "allowed" 8; d ls proj
echo "== question open while the network is away"; s 'run: touch second.txt'; sleep 4; docker exec $N ip link set eth0 down; sleep 3; t send-keys -t a Enter; sleep 40; tail_ "answered without a network" 16; docker exec $N ip link set eth0 up; sleep 20; tail_ "network back" 16; d ls proj
t send-keys -t a Escape; sleep 1
echo "== the laptop sleeps for 60 s in a turn"; s 'wait: 20 asleep'; sleep 3; ps_=$(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); kill -STOP $ps_; sleep 60; kill -CONT $ps_; sleep 15; tail_ "awake" 4
echo "== 5 minutes, and the host's daemon has ended meanwhile"; s 'wait: 10 five minutes'; sleep 3; docker exec $N ip link set eth0 down; sleep 300; tail_ "5 min away" 8; d onlybash daemon stop; docker exec $N ip link set eth0 up; sleep 40; tail_ "back" 6; s 'and on'; sleep 10; tail_ next 6; grep -c 'five minutes' $D/req
echo "== prompt, connection killed at once"; s 'run: echo k >> k.txt'; docker exec $N pkill -f 'sshd: dev'; sleep 20; tail_ "ssh killed" 6; d cat proj/k.txt
