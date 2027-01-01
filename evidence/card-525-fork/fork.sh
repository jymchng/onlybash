(cd $D/proj; git init -q; git -c user.name=x -c user.email=x@example.com commit -q --allow-empty -m one)
open; trust; sleep 1; s "hello"; sleep 5
G=$(command -v git); mkdir -p $D/bin; printf '#!/bin/sh\n[ -e %s/slow ] && exec sleep 60\nexec %s "$@"\n' $D $G > $D/bin/git; chmod +x $D/bin/git
q daemon stop | head -1; t kill-server; sleep 1; X="${X/PATH=/PATH=$D/bin:}"
open -c; wait_for "for agents"; sleep 1; touch $D/slow
s "/fork look at the tests"; sleep 6; see "01-while-it-waits"; wait_for "git took longer" 100; see "02-git-too-slow"
rm $D/slow; sleep 1; s "/fork look at the tests"; sleep 6; see "03-again"
