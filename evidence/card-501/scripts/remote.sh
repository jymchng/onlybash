# remote.sh CLIENT HOSTOLD HOSTNEW: a conversation on another computer (a second home behind an own sshd) while OnlyBash is updated there.
. /data/workspace/wt/tmp-501/tm.sh
mk host; H=$D; put $2; mk near; put $1; N=$D; echo $3 > $T/latest
at() { D=$1; B=$D/home/.local/bin/onlybash; }
S=$T/ssh; rm -rf $S; mkdir -m 700 $S; ssh-keygen -q -t ed25519 -N '' -f $S/hostkey; ssh-keygen -q -t ed25519 -N '' -f $S/me; cp $S/me.pub $S/keys
cat > $S/run <<E
#!/bin/sh
# Every command from ssh runs in the second home, never in the real one.
cd $H/repo || exit 1
exec env -i PATH=$H/home/.local/bin:/usr/bin:/bin LANG=C.UTF-8 HOME=$H/home ONLYBASH_HOME=$H/ob ONLYBASH_SOCKET_DIR=$H/sock GIT_CONFIG_GLOBAL=/dev/null sh -c "\$SSH_ORIGINAL_COMMAND"
E
chmod 700 $S/run
cat > $S/conf <<E
Port 18522
ListenAddress 127.0.0.1
HostKey $S/hostkey
AuthorizedKeysFile $S/keys
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
PidFile $S/pid
ForceCommand $S/run
E
/usr/sbin/sshd -f $S/conf -E $S/log; sleep 1
at $N; ob remote add box --ssh $(id -un)@127.0.0.1 --ssh-option Port=18522 --ssh-option IdentityFile=$S/me --ssh-option IdentitiesOnly=yes --ssh-option StrictHostKeyChecking=no --ssh-option UserKnownHostsFile=$S/known --ssh-option IdentityAgent=none --default-project-dir $H/repo </dev/null 2>&1 | tail -3
ob remote test box </dev/null 2>&1 | grep "✓"
at $H; ob -p "on the host" </dev/null; sid=$(ob agents --json --all </dev/null | grep -o 'ses_[a-z0-9]*' | head -1)
at $N; open far 100 onlybash attach box:$sid; sleep 5; trust far; sleep 5; key far 'tool: bash {"command":"sleep 20; echo far >> far.txt"}'; sleep 5; tm send-keys -t far Enter; sleep 3
echo "== $(date +%T) update on the host, while its turn runs"; at $H; ob update </dev/null 2>&1 | grep "updated\|The daemon"
sleep 30; echo "== $(date +%T) host daemon $(ob status </dev/null | sed -n 's/version: *//p')"; shot far | tail -24; at $N; key far 'after the update'; sleep 15; shot far | tail -20; cat $H/repo/far.txt; ob remote test box </dev/null 2>&1 | grep "✓"
tm kill-session -t far; endd; at $H; endd; kill $(cat $S/pid); rm -rf $N $H $S
