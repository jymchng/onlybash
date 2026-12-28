# A conversation opened again

The built program with a real model behind a proxy that writes down each request; a throwaway project and home. The path of the folder is replaced by `/tmp/demo`. Card #469.

* `before-rows` and `after-rows`, 100 and 60 columns: the same stored conversation. The
  results of `KillShell` and of the subagents were raw.
* `before-told-100`: the daemon was restarted while `tick.py` ran. The model waits
  for it, gets "no shell in this session" and gives up ("word is null").
* `after-told-100`: it is told that the command ended with the daemon, and starts it
  again at once. In the second run it also waited for the end, and each check passed.
