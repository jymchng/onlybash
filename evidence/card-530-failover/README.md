# A copy that is behind takes over (card #530)

`TestACopyThatIsBehindTakesOverPostgres`: two servers, each with a turn that runs; the copy stops
there. Then a turn begins and ends on each, and another begins. The database goes, the copy takes
over, the answers come.

* With the change: all six turns COMPLETED, their events numbered without a gap, one end each, one question
  to the model for each turn, and neither server can take up a turn of the other.
* Without it: `GetTask: task tsk_...: not found`, for a turn that a person had seen the answer of.

In CI the copy is a database made with TEMPLATE and renamed. Once, by hand, it was a real standby
(`pg_basebackup -R`, streaming, its receiver stopped, the first one killed, `pg_ctl promote` 3 s later, so
that it also answered as a copy that has not taken over yet); `real-standby.yml` and `.diff` are what
was run:

    WARN another database has taken over; what it lacked of the last writes of this server was written again written=24 "looked at"=32
    WARN another database has taken over; what it lacked of the last writes of this server was written again written=24 "looked at"=31
    --- PASS: TestACopyThatIsBehindTakesOverPostgres (9.80s)
    LOG:  selected new timeline ID: 2
