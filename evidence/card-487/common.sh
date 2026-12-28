serve
conf <<J
{"provider":"standin","promptSuggestionEnabled":false,"providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:$P/v1","model":"standin-1"}}$MORE}
J
printf 'test:\n\t@echo ok: 12 tests\ntidy:\n\t@echo tidied >> notes.txt\n' > $D/proj/Makefile; echo one > $D/proj/notes.txt
