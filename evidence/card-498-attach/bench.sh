#!/bin/bash
# bench.sh STEPS: a host reached over SSH in a container, a second one by URL, and this computer, all with a stand-in model.
T=/data/workspace/wt/tmp-498; BIN=${BIN:-/var/tmp/ob-round/bin-498}; HB=${HB:-$T/bin-old}; L=ob-498; D=$T/w; N=ob-card-498; P=$((21000+RANDOM%9000))
tmux -L $L kill-server 2>/dev/null; rm -rf $D; mkdir -p $D/home/.onlybash $D/home/.ssh $D/proj $D/bin; cd $D/proj; git init -q; echo here > where.txt; git add -A; git -c user.name=a -c user.email=a@example.com commit -qm one
docker network create --subnet 10.249.98.0/24 $N >/dev/null; G=10.249.98.1; H=10.249.98.2
python3 -I $T/st.py $P $G $D/req & S=$!
J='{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://'$G:$P'/v1","model":"standin-1"}}}'
echo "$J" > $D/home/.onlybash/settings.json; cp $T/key/id $D/home/.ssh/id; chmod 600 $D/home/.ssh/id
docker run -d --name $N --network $N --ip $H --cap-add NET_ADMIN --memory 700m --cpus 1 --pids-limit 300 ${RUNOPT:-} -v $HB:/usr/local/bin/onlybash:ro ob-card-498 >/dev/null
d(){ docker exec -u dev -e HOME=/home/dev -w /home/dev $N "$@"; }
docker cp -q $T/key/id.pub $N:/home/dev/.ssh/authorized_keys; docker exec $N chown dev /home/dev/.ssh/authorized_keys
d bash -c 'mkdir -p .onlybash proj; cat > .onlybash/settings.json; cd proj; git init -q; echo there > where.txt; git add -A; git commit -qm one' <<<"$J" 2>/dev/null
docker exec -i -u dev $N bash -c 'cat > /home/dev/.onlybash/settings.json' <<<"$J"
printf 'Host gpu\n HostName %s\n User dev\n IdentityFile %s\n StrictHostKeyChecking accept-new\n UserKnownHostsFile %s\n' $H $D/home/.ssh/id $D/home/.ssh/known_hosts > $D/ssh_config
printf '#!/bin/sh\nexec /usr/bin/ssh -F %s "$@"\n' $D/ssh_config > $D/bin/ssh; chmod +x $D/bin/ssh
X="env -i PATH=$D/bin:$PATH TERM=xterm-256color LANG=C.UTF-8 HOME=$D/home ONLYBASH_HOME=$D/home/.onlybash ${ENVS:-}"
q(){ (cd $D/proj; timeout ${W:-60} $X $BIN "$@" </dev/null 2>&1); }
t(){ tmux -L $L "$@"; }
trap '$X $BIN daemon stop >/dev/null 2>&1; t kill-server 2>/dev/null; kill $S 2>/dev/null; docker rm -f $N >/dev/null 2>&1; docker network rm $N >/dev/null 2>&1; p=$(grep -lz "^ONLYBASH_HOME=$D/" /proc/[0-9]*/environ 2>/dev/null | cut -d/ -f3); [ -z "$p" ] || { echo "left: $p"; kill $p; }' EXIT
NN=0; keep(){ [ -n "${SHOTS:-}" ] || return 0; mkdir -p "$SHOTS"; NN=$((NN+1)); local f="$SHOTS/$(printf %02d $NN)-$(tr -cs 'a-zA-Z0-9\n' - <<<"$1" | tr A-Z a-z | sed 's/^-//; s/-$//')-${COLS:-100}"; t capture-pane -p -t ${2:-a} > "$f.txt"; t capture-pane -e -p -t ${2:-a} > "$f.ansi"; }
see(){ keep "$1" ${2:-a}; echo "──── $1"; t capture-pane -p -t ${2:-a} | grep -v '^ *$'; }
wait_for(){ for i in $(seq ${3:-100}); do t capture-pane -p -t ${2:-a} | grep -qF -- "$1" && return; sleep .2; done; echo "!! never saw: $1"; see "at that time" ${2:-a}; return 1; }
open(){ local n=$1; shift; t -f /dev/null new-session -d -s $n -x ${COLS:-100} -y ${ROWS:-34} "cd $D/proj; $X $BIN $*; echo EXIT \$?; sleep 600"; }
s(){ t send-keys -t ${2:-a} -l "$1"; sleep .7; t send-keys -t ${2:-a} Enter; }
att(){ open $1 attach $2; wait_for "I trust" $1 60 && { sleep 1.5; t send-keys -t $1 Down; sleep 1; t send-keys -t $1 Enter; }; wait_for "for agents" $1 150; sleep 1; }
now(){ date +%s.%N; }; took(){ python3 -c "print('%s: %.1f s'%('$2',$(now)-$1))"; }
. $T/$1
