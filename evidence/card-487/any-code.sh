# "Don't ask again" for python3 in manual mode, then another script in plan mode, where the person is asked and not the judge.
MORE=',"useAutoModeDuringPlan":false'
. $EV/common.sh
printf 'print("a is done")\n' > $D/proj/a.py; printf 'open("notes.txt", "a").write("two\\n"); print("b is done")\n' > $D/proj/b.py
start --permission-mode default
say "run: python3 a.py"; wait_for "Do you want to proceed"; sleep 1; see 9-asked-in-manual-mode; t send-keys Down; sleep 0.5; t send-keys Enter; sleep 4
t send-keys BTab; sleep 0.7; t send-keys BTab; sleep 1.5
say "run: python3 b.py"; sleep 5; see 10-another-script-in-plan-mode
echo "notes:" $(cat $D/proj/notes.txt)
t send-keys Down; sleep 0.5; t send-keys Enter; sleep 4; say "run: python3 b.py"; sleep 5; see 11-exactly-this-command-again
echo "judged:" $(cat $D/judged 2>/dev/null)
