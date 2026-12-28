# Card #466: skills and agents from the administrator

Screens of the built program in tmux at 100 and 60 columns, with a stand-in for the model. The folder of
the run is shortened to `/work`; `ONLYBASH_MANAGED_SETTINGS` names `/work/etc/managed-settings.json`. The program
ran in a user namespace (`unshare -r`), in which the files belong to root. `.ansi` has the colours (`cat` it).

`managed/`: `@` offers the administrator's agent (01). `/skills` has their `deploy` and not the project's of the
same name (02). Its command and its `Stop` hook run without a question (03; the hook wrote its line to a file). When the
group can write to the folder of the agents, `onlybash config check` says why the agent does not count (04).
