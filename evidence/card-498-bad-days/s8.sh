q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"demo"}' | cut -c1-90
att a gpu:demo; s 'before' ; sleep 4
echo "== disk full"; docker exec $N sh -c 'df -h /home/dev/.onlybash | tail -1; dd if=/dev/zero of=/home/dev/.onlybash/fill bs=1M 2>&1 | tail -1'
s 'while the disk is full'; sleep 8; see "disk full"
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"another","host":"gpu","name":"two"}' | cut -c1-300
docker exec $N rm /home/dev/.onlybash/fill; s 'room again'; sleep 8; see "room again"; d pkill -f 'onlybash server'; sleep 3; q logs gpu:demo | tail -12
