q(){ (cd $D/proj; timeout 60 $X $BIN "$@" 2>&1 </dev/null | cut -c1-300); }
t kill-session -t 0 2>/dev/null
echo "== B has no checkpoints"; q -p --name bee --settings '{"fileSnapshots":false}' 'first of B'; q -p --settings '{"fileSnapshots":false}' --resume bee 'second of B'
t -f /dev/null new-session -d -s a -x 100 -y 30 "cd $D/proj; $X $BIN --permission-mode bypassPermissions; sleep 60"; sleep 1
wait_for "trust" a; t send-keys -t a Down; sleep 1; t send-keys -t a Enter; sleep 3; t send-keys -t a Down; sleep 1; t send-keys -t a Enter; wait_for "for agents" a; sleep 1
s(){ t send-keys -t a -l "$1"; sleep 1; t send-keys -t a Enter; sleep ${2:-4}; }
s 'run: echo of-A > a.txt; echo changed >> main.go'
s '/resume bee'; see "B resumed in the same terminal" a
s 'third of B'
t send-keys -t a BTab; sleep 1; see "another mode" a
s '/rewind 2 both'; see "rewind 2 both" a; t send-keys -t a Escape; sleep 1
s '/rewind'; see "rewind list" a; t send-keys -t a Up; sleep .5; t send-keys -t a Enter; sleep 2; see "what to restore" a; t send-keys -t a Enter; sleep 3; see "restored" a
echo "== files of A"; cat $D/proj/a.txt $D/proj/main.go
