. $EV/common.sh
start --permission-mode plan
say "run: make test"; wait_for "Done."; sleep 1; see 1-tests-run
say "run: sed -i s/one/two/ notes.txt"; sleep 4; see 2-an-edit-is-refused
say "run: make tidy"; sleep 5; see 3-the-judge-says-no
t send-keys C-x; sleep 0.3; t send-keys o; sleep 4; see 4-allowed-once
say "run: make tidy"; sleep 4; echo "allowed once:" $(cat $D/proj/notes.txt)
say "/rewind"; sleep 2; see 4b-rewind; t send-keys Enter; sleep 2; see 4c-rewind-what; t send-keys Enter; sleep 2; t send-keys Enter; sleep 3; see 4d-rewound
echo "notes.txt now:" $(cat $D/proj/notes.txt); echo "judged:"; cat $D/judged 2>/dev/null
