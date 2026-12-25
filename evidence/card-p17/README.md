# Card P17: PDF files and notebooks

The real program in tmux with a stand-in model that says how many pictures and
cells it got, at 100 and 60 columns, as plain text (`.txt`) and with colours
(`.ansi`). The pages are drawn by the real `pdftoppm` 25.03. "open: {…}" in a
prompt makes the stand-in call `view_image` with those arguments.

| Screen | What it shows |
|---|---|
| `01-*` | `@plan.pdf` (3 pages) goes along; `@report.pdf` (23 pages) says how many it has |
| `02-*` | pages 4 to 7 of the long one |
| `03-*` | `@sales.ipynb`: three cells and a picture |
| `04-*` | one cell of it |
| `05-*` | without `pdftoppm`: what to install |
