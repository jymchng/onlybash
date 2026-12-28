# The line about the cache in `/usage` (card #477)

The built program in tmux with a stand-in model that reports what it read from
its cache: a little more with each answer, and nothing for the prompt "forget".

- `01`: after the first answer, which can read nothing from a cache.
- `02`: after "two", "forget" and "three": one miss, with what had to be read
  again, 100 and 60 columns wide.
- `03`: after `/clear` the count begins again.
