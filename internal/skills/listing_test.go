package skills

import (
	"fmt"
	"strings"
	"testing"
)

// Card #541: with 60 skills the model saw the first 15 and took a wrong one.
func TestListingHasEverySkill(t *testing.T) {
	t.Parallel()
	many := func(n, size int) (list []Skill) {
		for i := range n {
			list = append(list, Skill{Name: fmt.Sprintf("skill-%03d", i), ModelInvocable: true,
				Description: fmt.Sprintf("Does job %03d. ", i) + strings.Repeat("ü", size)})
		}
		return list
	}
	for name, c := range map[string]struct {
		list     []Skill
		cut      int
		says     string // of the last skill
		overRoom bool
	}{
		"all fit":                  {many(10, 100), 0, "ü\n", false},
		"60 long ones":             {many(60, 900), 60, "- skill-059: Does job 059. üü", false},
		"a short one stays whole":  {append(many(60, 900), Skill{Name: "short", ModelInvocable: true, Description: "Packs boxes", WhenToUse: "at night"}), 60, "- short: Packs boxes at night\n", false},
		"no room for descriptions": {many(900, 50), 900, "- skill-899\n", false},
		"no room for the names":    {many(2000, 50), 2000, "- skill-1999\n", true},
		"by name only": {append(many(60, 900), Skill{Name: "bare", ModelInvocable: true, Mode: ModeNameOnly, Description: strings.Repeat("x", 900)}),
			60, "- bare\n", false},
	} {
		text, cut := Listing(c.list)
		if cut != c.cut || (len(text) > MaxListing) != c.overRoom {
			t.Errorf("%s: %d cut, %d bytes", name, cut, len(text))
		}
		for _, s := range c.list {
			if !strings.Contains(text, "- "+s.Name) {
				t.Errorf("%s: %s is not in it", name, s.Name)
				break
			}
		}
		if last := text[strings.LastIndex(text, "\n- ")+1:]; !strings.Contains(last, c.says) {
			t.Errorf("%s: the last is %q", name, last)
		}
	}
}

func TestTheReportCountsWhatIsListed(t *testing.T) {
	t.Parallel()
	var list []Skill
	for i := range 60 {
		list = append(list, Skill{Name: fmt.Sprint("skill-", i), ModelInvocable: true, Description: strings.Repeat("x", 900)})
	}
	costs := Costs(list, nil)
	if sum := CostSummary(costs, nil); costs[0].Tokens > 100 || !strings.Contains(sum, "The descriptions of 60 skills are shortened") {
		t.Errorf("%d tokens each: %s", costs[0].Tokens, sum)
	}
	if sum := CostSummary(Costs(list[:3], nil), nil); strings.Contains(sum, "shortened") {
		t.Error(sum)
	}
}
