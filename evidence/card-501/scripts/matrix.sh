. /data/workspace/wt/tmp-501/env.sh
new=$(cat $T/latest)
for v in ${*:-203 202 201 165 142 128}; do
 mk m$v; put $v
 echo "=== v0.8.$v -> v0.8.$new -> v0.8.$v -> v0.8.$new"
 say() { printf -- "--- $ %s\n" "$*"; }
 run() { say "onlybash $*"; ob "$@" </dev/null 2>&1 | head -${H:-8} | cut -c1-220; }
 run -p "hello"
 run schedule add "every 2h" "look"
 run update; H=4 run status; run --continue -p "second"
 say "install.sh, ONLYBASH_VERSION=v0.8.$v"; E env ONLYBASH_VERSION=v0.8.$v sh $T/../card-501/install.sh 2>&1 </dev/null | head -4
 H=2 run status; run --continue -p "third"; run schedule list
 run update; run --continue -p "fourth"; run schedule list
 (cd $D/ob; find . -name '*.bad*' -o -name '*damaged*'; ls daemon); ls -A $D/home/.local/bin
 endd; rm -rf $D
done
