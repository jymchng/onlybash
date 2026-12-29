# `onlybash doctor` and other computers (card #508)

`01-hosts.txt` is the new part of `onlybash doctor` with four stand-in hosts in
`remoteHosts`: one that answers, one that refuses the token, one that takes the
connection and never answers, one that is not there. Before, doctor said nothing
of hosts. The output is plain text of the command, so there is no `.ansi`, and it is not
wrapped to the width of the window.
