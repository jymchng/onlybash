# worktrees: a parent that changes nothing itself, its nested agent does; one that ended unchanged is written to again; two agents on one file; a dirty tree
. ./env.sh; mk w6; trustit; R=$D/repo; echo dirty >> $R/README.md 2>/dev/null || echo dirty > $R/README.md
python3 -c '
from d import *
n=task("deep",C(sh("echo precious > work.txt; pwd; git status --short")),Tx("deep done"),desc="deep")
print(P("main",C(task("mid",C(n),Tx("mid done"),desc="mid"),task("clean",C(sh("pwd; cat README.md")),Tx("clean done"),desc="clean"),task("w1",C(sh("echo 1 > same.txt")),Tx("w1 done"),desc="w1"),task("w2",C(sh("echo 2 > same.txt")),Tx("w2 done"),desc="w2")),Tx("wait"),Tx("wait"),C(sh("sleep 6")),C(msg("clean",P("again",C(sh("pwd; echo more > more.txt; git status --short")),Tx("again done")))),Tx("sent"),Tx("a"),Tx("b")))' > $D/prompt
ob -p --permission-mode bypassPermissions --output-format json < $D/prompt > $D/out 2> $D/errout; echo "exit $?"
python3 -I sum.py $D 1100 | grep -v "NAME main @@"; cat $D/errout; git -C $R worktree list; find $R -name "work.txt" -o -name same.txt -o -name more.txt; git -C $R status --short; endd
