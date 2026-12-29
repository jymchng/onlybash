q remote add gpu --ssh gpu --allow-spawn --default-project-dir /home/dev/proj >/dev/null
docker exec $N sh -c "mkdir -p $D && chown dev $D"; d sh -c "cp -r proj $D/proj"
q -p --permission-mode bypassPermissions 'tool: spawn_session {"prompt":"hello from here","host":"gpu","name":"same","project_dir":"'$D/proj'","isolation":"worktree"}' | cut -c1-300 | sed "s#$D#DIR#g"
WT=$(d sh -c "cd $D/proj; git worktree list" | awk 'NR==2{print $1}'); echo "worktree there: ${WT#$D}"
git -C $D/proj worktree add -q -b $(basename $WT)-here $WT; echo "of this computer" > $WT/mine.txt; (cd $WT; git add -A; git -c user.name=a -c user.email=a@example.com commit -qm mine; echo here > where.txt)
att a gpu:same; s '!cat where.txt; hostname'; sleep 4; see "shell command"
s '/memory'; sleep 2; see memory; t send-keys -t a Escape; sleep 1
t send-keys -t a C-c; sleep .5; t send-keys -t a C-c; sleep 4; see "after leaving"; t send-keys -t a Enter; sleep 2
echo "this computer's worktree: $(ls $WT 2>&1 | tr '\n' ' ')"
