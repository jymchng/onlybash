package runtime

// runSkillText is /run-skill-generator: the recipe that /run and /verify look
// for first.
const runSkillText = `Write a skill that says how this project's app is built, started and used, so that /run, /verify and other agents need not find out again.

First see what there is, from the top of the repository, whatever folder you are in: git ls-files -co --exclude-standard '*skills/run-*/SKILL.md' '*skills/verify/SKILL.md', then AGENTS.md, CLAUDE.md, the README, package.json, a Makefile or compose file, the CI configuration. A recipe that is there is the one to bring up to date, not to write a second time. In a repository with several apps take the one of the folder you are in; when that does not decide it, ask.

Then get the app to run from a clean environment, since a recipe that leans on what happens to be installed or built here is of no use to others. Make a copy of what is committed in a new temporary folder (git clone --local), go by the recipe there, and write down each thing that was missing: programs, packages, variables, files, services, data. Take free ports, test data and made-up values. Install nothing outside that folder and change no setting of the machine without asking; what the recipe takes for granted, it names. When a key or an account of the person is needed, say which and stop there: never copy a value out of their environment or an .env file. Use the app as its users do, until you have seen it answer: a command line tool with real arguments, requests to a server, a terminal program in tmux, a page in a browser.

Write what worked to .claude/skills/run-NAME/SKILL.md, NAME being the app's in small letters and dashes, in the folder of the app where a repository has several, else at the top. Its header has name (run-NAME) and description (what the app is, and that this is how to build, start and use it). Below, briefly:
- what must be installed, with versions that worked
- the commands to install and build, each as it ran
- the variables: names, what they are for, a value to test with, never a real secret
- how to start it, how to see that it is up, how to stop it
- how to use it once, with what it answered
- what went wrong on the way and what helped
When starting takes more than two or three commands, put them into a script beside the file, which stops what it started, and have the skill call it.

At the end go by the finished file once more in a second clean copy, word for word, and mend what fails. Then stop what you started and remove the copies. Do not commit. Answer with where the skill is, what you ran to try it and what it answered, and what a reader still has to have or decide.

`
