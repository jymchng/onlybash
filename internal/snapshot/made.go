package snapshot

// madeByTools are ignore rules for what interpreters, test runners, package
// managers and file browsers put into a project by themselves. Without them
// a project that has no .gitignore lists eleven .pyc files next to the one
// file that a turn changed (card #457). Only names that nobody gives a file
// of their own: "build", "dist" and "vendor" are not here. What git tracks is
// covered whatever its name.
const madeByTools = `__pycache__/
*.py[co]
.pytest_cache/
.mypy_cache/
.ruff_cache/
node_modules/
.DS_Store
Thumbs.db
`
