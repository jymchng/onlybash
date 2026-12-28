# manual mode: a skill's allowed-tools covers the agent's own command until the turn ends
mkdir -p $D/home/.claude/skills/release; printf -- '---\ndescription: Release it.\nallowed-tools: Bash(touch *)\n---\nrun: touch released.txt\n' > $D/home/.claude/skills/release/SKILL.md
cat > $D/home/.onlybash/settings.json <<J
{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}},
 "permissions":{"defaultMode":"default","deny":["Bash(rm *) now"]}}
J
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 1
t send-keys "/release" Enter; sleep 6; see "typed skill"
t send-keys Escape; sleep 2
t send-keys "run: touch later.txt" Enter; sleep 5; see "next turn asks"
{ echo '$ onlybash config check'; (cd $D/proj; $X $BIN config check 2>&1); echo '$ head -c 11000000 /dev/zero | onlybash -p "sum up"'; (cd $D/proj; head -c 11000000 /dev/zero | $X $BIN -p "sum up" 2>&1; echo "exit ${PIPESTATUS[1]}"); } | sed "s#$D#DIR#g" > $D/c.txt
cat $D/c.txt; [ -z "${SHOTS:-}" ] || cp $D/c.txt $SHOTS/03-commands.txt
