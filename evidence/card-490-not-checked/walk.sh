kill $S; python3 -I $T/st.py $P $D/req & S=$!; sleep 1
q(){ (cd ${W:-$D/proj}; timeout 60 $X $BIN "$@" 2>&1 </dev/null | cut -c1-300); }
t kill-session -t 0 2>/dev/null; (cd $D/proj; git add -A; git -c user.name=a -c user.email=a@example.com commit -qm one)
cp $T/good.png $T/cut.png $T/crc.png $D/proj/
last(){ python3 -I - $D/req <<'P'
import json,sys
r=[json.loads(l) for l in open(sys.argv[1])][-1]; print('   pictures in the request:',json.dumps(r['messages']).count('data:image'))
P
}
echo "== pictures"; for f in good cut crc; do q -p "see @$f.png" | grep -v '^Line\|^$\|Hello'; last; q -p --permission-mode bypassPermissions "view: $f.png" | tail -1; last; done
echo "== nothing of it left a second after the command"
for i in 1 2 3; do q -p --no-session-persistence "words-$i"; sleep 1; grep -rl "words-$i" $D/home || echo "nowhere"; done
echo "== a worktree with another session's work"
t -f /dev/null new-session -d -s a -x ${COLS:-100} -y 30 "cd $D/proj; $X $BIN --worktree feat; echo LEFT; sleep 60"; sleep 1
wait_for "trust" a; t send-keys -t a Down; sleep 1; t send-keys -t a Enter; wait_for "for agents" a; sleep 1
s(){ t send-keys -t a -l "$1"; sleep 1; t send-keys -t a Enter; sleep ${2:-4}; }
s 'hello'
WT=$(ls -d $D/proj/.onlybash/worktrees/feat $D/proj/.claude/worktrees/feat 2>/dev/null | head -1); echo "worktree: $WT"; mkdir -p $WT/sub
W=$WT/sub q -p --permission-mode bypassPermissions 'run: echo mine > kept.txt'
s '/list-agents' 2; see "peers" a
t send-keys -t a C-c; sleep .5; t send-keys -t a C-c; sleep 5; see "after leaving" a
ls $WT/sub; git -C $D/proj worktree list | wc -l
echo "== a background session there is taken off the list"
q --bg --name bgone 'hello'; sleep 3; q rm bgone; ls $WT/sub
