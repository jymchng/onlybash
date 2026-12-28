package runtime

// reviewDepth is what a level of /code-review asks for besides the reasoning
// effort, which not every model has. As in Claude Code, low reports what is
// certain, and the levels above it look at more. Without a level, and at
// medium, the review is the ordinary one.
var reviewDepth = map[string]string{
	"low": "This is a quick review. Report only what you are certain of after you read the code: a few findings, each a real bug. Leave out what is only possible.\n\n",
	"high": "This is a thorough review. Read each changed file as a whole, the callers of what changed and the tests. When you have your findings, go through the diff once more for what you missed.\n\n" +
		notCertain,
	"xhigh": "This is a very thorough review. Read each changed file as a whole, the callers of what changed and the tests. " + eachFunction +
		"When you have your findings, go through the diff once more for what you missed.\n\n" + notCertain,
	"max": "This is the most thorough review there is; it may take long. Read each changed file as a whole, everything that calls or is called by what changed, and the tests. " + eachFunction +
		"Where you can, run the tests or the code to see whether a suspicion is true. Go through the diff again until a pass finds nothing new.\n\n" + notCertain,
}

const (
	eachFunction = "For each changed function, think through empty and very large input, zero and negative numbers, missing values, errors on the way, and use by two at once. "
	notCertain   = "Report a likely bug too when you could not prove it, and say then that it is not certain and what would show it.\n\n"
)
