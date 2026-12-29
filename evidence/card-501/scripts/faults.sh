. /data/workspace/wt/tmp-501/env.sh
old=${1:-203}; new=$(cat $T/latest)
st() { echo "   program: $(ob version </dev/null 2>&1 | head -1 | cut -c1-20) · left in the folder: $(ls -A $D/home/.local/bin | tr '\n' ' ') · -p: $(ob --continue -p "after $1" </dev/null 2>&1 | tail -1 | cut -c1-90) · daemon $(ob status </dev/null | sed -n 's/version: *//p')"; }
fresh() { mk f; put $old; ob -p hello </dev/null >/dev/null 2>&1; }
drop() { endd; chmod -R u+w $D; rm -rf $D; echo ok > $T/mode; }
for m in cut sum limit signin; do fresh; echo $m > $T/mode; echo "* $m"; ob update </dev/null 2>&1 | grep -v '^$' | tail -2 | cut -c1-300; echo ok >$T/mode; st $m; drop; done
echo "* no network"; fresh; PP=1; ob update </dev/null 2>&1 | tail -2 | cut -c1-300; PP=18501; st; drop
echo "* network goes away in the middle (hang), ctrl+c after 4 s"; fresh; echo hang > $T/mode; EX=; E timeout -s INT 4 $B update </dev/null 2>&1 | tail -2; echo ok > $T/mode; st; drop
echo "* folder read-only"; fresh; chmod a-w $D/home/.local/bin; ob update </dev/null 2>&1 | tail -2 | cut -c1-300; chmod u+w $D/home/.local/bin; st; drop
echo "* the program itself read-only"; fresh; chmod a-w $B; ob update </dev/null 2>&1 | sed -n 2p | cut -c1-300; st; ls -l $B | cut -c1-10; drop
echo "* two at once"; fresh; (ob update </dev/null 2>&1 | sed -n 2p) & ob update </dev/null 2>&1 | sed -n 2p; wait; st; drop
echo "* a link to the program"; fresh; mkdir $D/home/opt; mv $B $D/home/opt/onlybash; ln -s ../../opt/onlybash $B; ob update </dev/null 2>&1 | sed -n 2p; ls -l $D/home/.local/bin $D/home/opt | cut -c1-10,40-; st; echo "  install.sh:"; E env ONLYBASH_VERSION=v0.8.$old sh $T/../card-501/install.sh 2>&1 </dev/null | sed -n 2p; ls -l $D/home/.local/bin $D/home/opt| cut -c1-10,40-; drop
for s in KILL; do for w in 0.3 0.6 0.9 1.2 1.5 1.8 2.1 2.5 3; do fresh; echo "* killed after $w s"; E timeout -s $s $w $B update </dev/null 2>&1 | grep -v '^$' | sed -n 2,3p | cut -c1-120; st; drop; done; done
