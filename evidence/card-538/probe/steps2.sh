exec 2>&1; A="--permission-mode manual"; B1=$(printf 'run: cat <<'"'"'EOF'"'"' > m.txt; echo end')
c(){ grep -av 'Tip\|^$' | tail -${1:-1} | cut -c1-330; }
n 332 defaultMode; set_ ',"permissions":{"defaultMode":"default"}'; $O -p 'run: touch made332' | c; ls made332; set_
n 211 read-only settings; chmod 500 $D/home/.onlybash; chmod 400 $D/home/.onlybash/settings.json; $O -p '/config theme=dark'; echo "exit $?"; chmod 700 $D/home/.onlybash; chmod 600 $D/home/.onlybash/settings.json
n 353 a mistyped rule stays; set_ ',"permissions":{"allow":["Bsh(ls)","Bash(ls"]},"unknownKey":7'; $O -p '/config theme=dark' | c 3; grep -o 'Bsh(ls)\|"Bash(ls"\|unknownKey' $D/home/.onlybash/settings.json; set_
n 75 variable then ls; $O -p 'run: X=1; ls' $A | c
n 128 long heredoc naming a denied command; set_ ',"permissions":{"deny":["Bash(git push *)"]}'
python3 -Ic 'import json; b="cat <<'"'"'EOF'"'"' > long.txt\n"+"git push origin main is only text\n"*400+"EOF\nwc -l long.txt"; print("calls: "+json.dumps([["bash",{"command":b}]]))' > $D/q; $O -p "$(cat $D/q)" --permission-mode acceptEdits | c; $O -p 'run: git push origin main' $Y | c; set_
n 74 a shell that is a wrapper; printf '#!/bin/sh\nexec sh "$@"\n' > $D/wrap; chmod +x $D/wrap; E0=$E; E="$E ONLYBASH_SHELL=$D/wrap"; $E timeout 60 $BIN -p 'run: echo in-wrapper' $Y | c; E=$E0
n 283 reading a skill folder; mkdir -p .claude/skills/pay; echo x > .claude/skills/pay/data; $O -p 'run: cp .claude/skills/pay/data copy283' --permission-mode acceptEdits | c; ls copy283
n 285 purge that cannot read; mkdir -p $D/pr; (cd $D/pr; $O -p hi >/dev/null); S1=$(ls -d $D/home/.onlybash/sessions 2>/dev/null); echo "sessions: ${S1:+there}"; chmod 000 $S1; $O purge $D/pr -y | c 3; echo "exit ${PIPESTATUS[0]}"; chmod 700 $S1
n 318 a skill just saved; $O -p 'calls: [["bash",{"command":"mkdir -p .claude/skills/fresh; printf -- \"---\\nname: fresh\\ndescription: d\\n---\\nFRESHWORD\\n\" > .claude/skills/fresh/SKILL.md"}]]' $Y >/dev/null; $O -p -c /fresh | c; has FRESHWORD
n 149 skills of an added folder; mkdir -p $D/other/.claude/skills/oth; printf -- '---\nname: oth\ndescription: d\n---\nOTHWORD\n' > $D/other/.claude/skills/oth/SKILL.md; $O -p /oth --add-dir $D/other | c; has OTHWORD
n 3 the folder is renamed; mkdir $D/ren; (cd $D/ren; mv $D/ren $D/ren2; $O -p 'run: pwd; ls' $Y | c)
n 271 AGENTS.md of a subfolder; mkdir -p sub; echo SUBWORD > sub/AGENTS.md; echo a > sub/f; $O -p 'run: cat sub/f' $Y >/dev/null; has SUBWORD
n 101 stop of nothing; $O -p "/goal"; echo $?
