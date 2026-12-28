# a skill with a name as people give them to Claude Code's
mkdir -p $D/home/.claude/skills/Code_Review; printf -- '---\ndescription: Review the change as our team does.\n---\nReview it now.\n' > $D/home/.claude/skills/Code_Review/SKILL.md
wait_for "[y/n]"; t send-keys y Enter; wait_for "❯"; sleep 1
t send-keys "/Code_" ; sleep 1; see "completion"
t send-keys "Review now"; sleep 1; t send-keys Enter; sleep 4; see "run"
$X $BIN skills 2>&1 | grep -i -A2 'code_' > $D/s.txt; cat $D/s.txt; [ -z "${SHOTS:-}" ] || cp $D/s.txt $SHOTS/03-onlybash-skills.txt
