# git can make no worktree (its folder is read-only, as with a full disk): is it said?
. ./env.sh; W=${1:-100}; mk w9$W; trustit; mkdir -p $D/repo/.onlybash/worktrees; printf '*\n' > $D/repo/.onlybash/worktrees/.gitignore; chmod 555 $D/repo/.onlybash/worktrees
python3 -c '
from d import *
print(P("main",C(task("one",C(sh("pwd")),C(sh("sleep 5")),Tx("one done"),desc="read one")),C(sh("sleep 2")),Tx("started")))' > $D/prompt
H=40 open g $W --permission-mode bypassPermissions; trustkey g; waitfor g "permissions on" 60; key g "$(cat $D/prompt)"; sleep 12; shot g | tail -28
tm kill-session -t g; endd; chmod 755 $D/repo/.onlybash/worktrees
