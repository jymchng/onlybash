q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo"}' | cut -c1-100
net(){ docker exec $N ip link set eth0 $1; }
docker exec $N tc qdisc add dev eth0 root netem delay 1ms && echo "netem works"; docker exec $N tc qdisc del dev eth0 root
att a gpu:demo; s 'wait: 12 first turn'; sleep 3; net down; echo "down 5 s"; sleep 5; see "during 5 s"; net up; sleep 12; see "after 5 s"
s 'wait: 20 second turn'; sleep 2; docker exec $N pkill -f 'sshd: dev'; sleep 3; see "ssh killed 3 s ago"; sleep 6; see "ssh killed 9 s ago"; sleep 14; see "ssh killed 23 s ago"
net down; s 'third while down'; sleep 6; see "prompt while down 6 s"; sleep 30; see "prompt while down 36 s"; net up; sleep 8; see "up again"
grep -c 'third while down' $D/req
