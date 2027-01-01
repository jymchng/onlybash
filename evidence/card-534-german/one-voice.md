# German, read as a second reader

All 2472 texts of `internal/i18n/de.json` were read from top to bottom against
the English ones. 138 changed, by the reason for it:

## Befehlszeile, Exitcode: one word each

```text
English: Check failed (exit %d)
before:  Prüfung nicht bestanden (Exit-Code %d)
now:     Prüfung nicht bestanden (Exitcode %d)

English: Usage: /schedule, or /%s⏎The rest is on the command line: onlybash schedule show|pause|resume|run|rm ID
before:  Gebrauch: /schedule oder /%s⏎Der Rest geht auf der Kommandozeile: onlybash schedule show|pause|resume|run|rm ID
now:     Aufruf: /schedule oder /%s⏎Der Rest geht auf der Befehlszeile: onlybash schedule show|pause|resume|run|rm ID

English: failed (exit %d)
before:  nicht bestanden (Exit-Code %d)
now:     nicht bestanden (Exitcode %d)
```

## Effort (the name of the setting), not Aufwand

```text
English: · effort %s
before:  · Aufwand %s
now:     · Effort %s

English: Change the effort to %s?
before:  Aufwand auf %s ändern?
now:     Effort auf %s ändern?

English: Could not save the effort for new conversations:
before:  Der Aufwand für neue Unterhaltungen wurde nicht gespeichert:
now:     Der Effort für neue Unterhaltungen wurde nicht gespeichert:

English: With this model each effort level has a cache of its own
before:  Bei diesem Modell hat jede Stufe des Aufwands einen eigenen Cache
now:     Bei diesem Modell hat jede Effort-Stufe einen eigenen Cache
```

## Ordner, not Verzeichnis

```text
English: Add a Working Directory
before:  Arbeitsverzeichnis hinzufügen
now:     Arbeitsordner hinzufügen

English: Add directory to workspace
before:  Verzeichnis zum Arbeitsbereich hinzufügen
now:     Ordner zum Arbeitsbereich hinzufügen

English: Add directory…
before:  Verzeichnis hinzufügen…
now:     Ordner hinzufügen…

English: Added %s as a working directory for this session
before:  %s ist jetzt ein Arbeitsverzeichnis dieser Sitzung
now:     %s ist jetzt ein Arbeitsordner dieser Sitzung

English: Directory path
before:  Pfad des Verzeichnisses
now:     Pfad des Ordners

English: Remove directory from workspace?
before:  Verzeichnis aus dem Arbeitsbereich entfernen?
now:     Ordner aus dem Arbeitsbereich entfernen?

English: Removed %s from the working directories
before:  %s ist kein Arbeitsverzeichnis mehr
now:     %s ist kein Arbeitsordner mehr

English: The index of auto memory, MEMORY.md, is too long: %s. Shorten it in /memory, or ask the agent to.
before:  Das Verzeichnis der eigenen Notizen, MEMORY.md, ist zu lang: %s. Kürze es in /memory, oder bitte den Agenten darum.
now:     Die Liste der eigenen Notizen, MEMORY.md, ist zu lang: %s. Kürze sie in /memory, oder bitte den Agenten darum.

English: listed %d directories
before:  %d Verzeichnis aufgelistet / %d Verzeichnisse aufgelistet
now:     %d Ordner aufgelistet / %d Ordner aufgelistet
```

## Änderungen erlaubt, as the footer says it: 'frei' said little, 'freigegeben' was another word

```text
English: OnlyBash can read files in the workspace, and make edits when auto-accept edits is on.
before:  OnlyBash kann Dateien im Arbeitsbereich lesen, und ändern, wenn Änderungen freigegeben sind.
now:     OnlyBash kann Dateien im Arbeitsbereich lesen, und ändern, wenn „Änderungen erlaubt“ an ist.

English: OnlyBash will be able to read files in this directory and make edits when auto-accept edits is on.
before:  OnlyBash kann dann Dateien in diesem Verzeichnis lesen, und ändern, wenn Änderungen freigegeben sind.
now:     OnlyBash kann dann Dateien in diesem Ordner lesen, und ändern, wenn „Änderungen erlaubt“ an ist.

English: accept edits in the footer
before:  Änderungen annehmen, in der Fußzeile
now:     Änderungen erlaubt, in der Fußzeile

English: ⏵⏵ accept edits on
before:  ⏵⏵ Änderungen frei
now:     ⏵⏵ Änderungen erlaubt
```

## Eingabe, not Prompt (Prompt-Cache and System-Prompt stay)

```text
English: · not listed in the prompt
before:  · nicht im Prompt aufgeführt
now:     · nicht in den Anweisungen genannt

English: %d prompts
before:  %d Prompt / %d Prompts
now:     %d Eingabe / %d Eingaben

English: A picture cannot be pasted for %s. Copy the file there and give its full path in the prompt.
before:  Ein Bild lässt sich für %s nicht einfügen. Kopiere die Datei dorthin und nenne ihren vollen Pfad im Prompt.
now:     Ein Bild lässt sich für %s nicht einfügen. Kopiere die Datei dorthin und nenne ihren vollen Pfad in der Eingabe.

English: Prompt caching is off (%s), so every turn pays for the whole conversation anew. To turn it on, take the variable away and run onlybash restart
before:  Das Prompt-Caching ist aus (%s): Jede Runde bezahlt die ganze Unterhaltung neu. Zum Einschalten die Variable entfernen und ausführen: onlybash restart
now:     Der Prompt-Cache ist aus (%s): Jede Runde bezahlt die ganze Unterhaltung neu. Zum Einschalten die Variable entfernen und ausführen: onlybash restart
```

## Unterhaltung, not Gespräch

```text
English: A different way to work with OnlyBash: hand off a bigger task than you would chat through, and OnlyBash organizes it in the sections above so you know when it needs you.
before:  Eine andere Art, mit OnlyBash zu arbeiten: Gib eine größere Aufgabe ab, als du im Gespräch lösen würdest. OnlyBash ordnet sie oben ein, und du siehst, wann es dich braucht.
now:     Eine andere Art, mit OnlyBash zu arbeiten: Gib eine größere Aufgabe ab, als du sie in einer Unterhaltung lösen würdest. OnlyBash ordnet sie oben ein, und du siehst, wann es dich braucht.

English: Find an old conversation
before:  Altes Gespräch finden
now:     Alte Unterhaltung finden
```

## Zusammenfassen, not Verdichten or Kürzen; its Fenster, not Grenze

```text
English: Auto-compact window
before:  Grenze zum Zusammenfassen
now:     Fenster zum Zusammenfassen

English: Context left until auto-compact: %d%%
before:  Kontext bis zum automatischen Verdichten: %d%%
now:     Kontext bis zum automatischen Zusammenfassen: %d%%

English: Go Back to Before an Earlier Prompt, or Summarize From or Up to It (also /undo, /checkpoint)
before:  Zurück vor eine Eingabe, oder ab oder bis zu ihr kürzen (auch /undo, /checkpoint)
now:     Zurück vor eine Eingabe, oder ab oder bis zu ihr zusammenfassen (auch /undo, /checkpoint)

English: auto-compact off
before:  Auto-Zusammenfassen aus
now:     automatisches Zusammenfassen aus

English: auto-compact on at %s tokens
before:  Auto-Zusammenfassen an ab %s Token
now:     automatisches Zusammenfassen an, ab %s Token
```

## Standard, not Vorgabe

```text
English: Could not save the default for new conversations:
before:  Die Vorgabe für neue Unterhaltungen ließ sich nicht speichern:
now:     Der Standard für neue Unterhaltungen ließ sich nicht speichern:

English: Scope: default for new sessions
before:  Gilt: als Vorgabe für neue Sitzungen
now:     Gilt: als Standard für neue Sitzungen

English: Session color reset to default
before:  Farbe der Sitzung ist wieder die übliche
now:     Die Sitzung hat wieder die Farbe des Standards

English: the server's default
before:  Vorgabe des Servers
now:     Standard des Servers
```

## gescheitert, not fehlgeschlagen

```text
English: · %d failed
before:  · %d fehlgeschlagen
now:     · %d gescheitert

English: %d failed
before:  %d fehlgeschlagen
now:     %d gescheitert

English: Connection failed
before:  Verbindung fehlgeschlagen
now:     Verbindung gescheitert

English: Model request failed
before:  Anfrage an das Modell fehlgeschlagen
now:     Anfrage an das Modell gescheitert

English: PreToolUse hook failed: %s
before:  PreToolUse-Hook fehlgeschlagen: %s
now:     PreToolUse-Hook gescheitert: %s

English: failed · retrying
before:  fehlgeschlagen · neuer Versuch läuft
now:     gescheitert · neuer Versuch läuft

English: failed, retrying: %s
before:  fehlgeschlagen, neuer Versuch läuft: %s
now:     gescheitert, neuer Versuch läuft: %s
```

## ablehnen, not verweigern

```text
English: No recent blocks. Tool calls OnlyBash refuses will appear here.
before:  Nichts blockiert. Werkzeugaufrufe, die OnlyBash verweigert, erscheinen hier.
now:     Nichts blockiert. Werkzeugaufrufe, die OnlyBash ablehnt, erscheinen hier.

English: The sandbox refused a connection to %s · /permissions
before:  Die Sandbox hat eine Verbindung zu %s verweigert · /permissions
now:     Die Sandbox hat eine Verbindung zu %s abgelehnt · /permissions

English: Tool calls refused in this conversation, newest first.
before:  In dieser Unterhaltung verweigerte Werkzeugaufrufe, neueste zuerst.
now:     In dieser Unterhaltung abgelehnte Werkzeugaufrufe, neueste zuerst.
```

## Ratenlimit; Limits of the provider, not Grenzen

```text
English: Check provider limits, wait for reset, or use /model before resuming
before:  Prüfe die Grenzen beim Anbieter, warte auf den Neubeginn oder nimm /model, bevor es weitergeht
now:     Prüfe die Limits des Anbieters, warte auf den Neubeginn oder nimm /model, bevor es weitergeht

English: Rate limit reached · it ends %s
before:  Rate-Limit erreicht · es endet %s
now:     Ratenlimit erreicht · es endet %s

English: Rate limited
before:  Rate-Limit erreicht
now:     Ratenlimit erreicht

English: The rate limit has ended
before:  Das Rate-Limit ist vorbei
now:     Das Ratenlimit ist vorbei

English: provider quota exhausted · check provider limits, wait for reset, or use /model
before:  Kontingent beim Anbieter aufgebraucht · prüfe die Grenzen, warte auf den Neubeginn oder nimm /model
now:     Kontingent beim Anbieter aufgebraucht · prüfe die Limits des Anbieters, warte auf den Neubeginn oder nimm /model

English: the provider's rate limit is reached
before:  das Limit des Anbieters ist erreicht
now:     das Ratenlimit des Anbieters ist erreicht
```

## Monitor, not Beobachtung

```text
English: Monitors
before:  Beobachtungen
now:     Monitore

English: monitor of %s
before:  Beobachtung von %s
now:     Monitor von %s

English: monitor of %s · %s
before:  Beobachtung von %s · %s
now:     Monitor von %s · %s

English: watch
before:  Beobachtung
now:     Monitor
```

## Planmodus, Modus: not Planungs-, Berechtigungs-

```text
English: Default permission mode
before:  Modus für Erlaubnisse
now:     Erlaubnismodus am Anfang

English: Turn On Plan Mode or View the Plan
before:  Planungsmodus einschalten oder den Plan ansehen
now:     Planmodus einschalten oder den Plan ansehen

English: Your next prompt gets a plan first. The permission mode stays as it is; shift+tab turns on plan mode.
before:  Deine nächste Eingabe bekommt zuerst einen Plan. Der Berechtigungsmodus bleibt, wie er ist; Shift+Tab schaltet den Planmodus ein.
now:     Deine nächste Eingabe bekommt zuerst einen Plan. Der Modus bleibt, wie er ist; shift+tab schaltet den Planmodus ein.
```

## benutzen, not verwenden or nutzen

```text
English: Any use of the %s tool
before:  Jede Verwendung des Werkzeugs %s
now:     Jeder Gebrauch des Werkzeugs %s

English: Check provider limits or use /model
before:  Prüfe die Limits des Anbieters oder nutze /model
now:     Prüfe die Limits des Anbieters oder nimm /model

English: Continue automatically at usage limit
before:  Nach Nutzungslimit von selbst weiter
now:     Nach dem Limit des Anbieters von selbst weiter

English: The plan is no longer asked about, so what you saved was not used.
before:  Nach dem Plan wird nicht mehr gefragt, darum wurde das Gespeicherte nicht verwendet.
now:     Nach dem Plan wird nicht mehr gefragt, darum wurde das Gespeicherte nicht benutzt.

English: This session does not use the per-user daemon (--server); restart that server yourself
before:  Diese Sitzung nutzt nicht den eigenen Daemon (--server); starte jenen Server selbst neu
now:     Diese Sitzung benutzt nicht den eigenen Daemon (--server); starte jenen Server selbst neu

English: Tip: Say "fan out subagents" to run work in parallel
before:  Tipp: „Nutze Subagenten“ lässt parallel arbeiten
now:     Tipp: „Benutze Subagenten“ lässt parallel arbeiten

English: Which provider should OnlyBash use?
before:  Welchen Anbieter soll OnlyBash verwenden?
now:     Welchen Anbieter soll OnlyBash benutzen?

English: settings %s: not known to this version of OnlyBash, so not used: %s. The rest of the file applies
before:  Einstellungen %s: Diese Version von OnlyBash kennt nicht und verwendet daher nicht: %s. Der Rest der Datei gilt
now:     Einstellungen %s: Diese Version von OnlyBash kennt nicht und benutzt daher nicht: %s. Der Rest der Datei gilt

English: settings %s: not used: %s. Reason: %s. To look at them and use them, run: %s
before:  Einstellungen %s: nicht verwendet: %s. Grund: %s. Zum Ansehen und Verwenden: %s
now:     Einstellungen %s: nicht benutzt: %s. Grund: %s. Zum Ansehen und Benutzen: %s

English: settings %s: not used: %s. Reason: %s. To use them, put them in %s
before:  Einstellungen %s: nicht verwendet: %s. Grund: %s. Damit sie gelten, schreibe sie in %s
now:     Einstellungen %s: nicht benutzt: %s. Grund: %s. Damit sie gelten, schreibe sie in %s

English: uses your account there
before:  nutzt dein Konto dort
now:     benutzt dein Konto dort

English: uses your plan, signs in with the browser
before:  nutzt deinen Tarif, Anmeldung im Browser
now:     benutzt deinen Tarif, Anmeldung im Browser
```

## Aufruf: for usage, not Gebrauch or Benutzung

```text
English: Couldn't generate a name: no conversation yet. Usage: /rename <name>
before:  Kein Name möglich: Es gibt noch keine Unterhaltung. Gebrauch: /rename <Name>
now:     Kein Name möglich: Es gibt noch keine Unterhaltung. Aufruf: /rename <Name>

English: Usage: /%s
before:  Gebrauch: /%s
now:     Aufruf: /%s

English: Usage: /btw <question>. It is asked aside and does not join the conversation.
before:  Gebrauch: /btw <Frage>. Sie wird nebenbei gestellt und kommt nicht in die Unterhaltung.
now:     Aufruf: /btw <Frage>. Sie wird nebenbei gestellt und kommt nicht in die Unterhaltung.

English: Usage: /cd <path>. This is
before:  Gebrauch: /cd <Pfad>. Hier ist
now:     Aufruf: /cd <Pfad>. Hier ist

English: Usage: /config key=value, such as /config theme=dark. key= removes a setting. /config --help lists the keys.
before:  Benutzung: /config Schlüssel=Wert, etwa /config theme=dark. Schlüssel= entfernt eine Einstellung. /config --help nennt die Schlüssel.
now:     Aufruf: /config Schlüssel=Wert, etwa /config theme=dark. Schlüssel= entfernt eine Einstellung. /config --help nennt die Schlüssel.

English: Usage: /context [all]
before:  Gebrauch: /context [all]
now:     Aufruf: /context [all]

English: Usage: /copy [n] — n counts back from the latest response
before:  Gebrauch: /copy [n] — n zählt von der letzten Antwort zurück
now:     Aufruf: /copy [n] — n zählt von der letzten Antwort zurück

English: Usage: /effort ultracode [on|off]
before:  Gebrauch: /effort ultracode [on|off]
now:     Aufruf: /effort ultracode [on|off]

English: Usage: /permissions allow|ask|deny <rule> [--user] · /permissions remove <rule> [--user] · e.g. /permissions allow Bash(git status)
before:  Gebrauch: /permissions allow|ask|deny <Regel> [--user] · /permissions remove <Regel> [--user] · etwa /permissions allow Bash(git status)
now:     Aufruf: /permissions allow|ask|deny <Regel> [--user] · /permissions remove <Regel> [--user] · etwa /permissions allow Bash(git status)

English: Usage: /sandbox [auto-allow|regular|off]
before:  Gebrauch: /sandbox [auto-allow|regular|off]
now:     Aufruf: /sandbox [auto-allow|regular|off]

English: Usage: /subtask <task>. A subagent that has this conversation works on it while you go on.
before:  Gebrauch: /subtask <Aufgabe>. Ein Subagent mit dieser Unterhaltung arbeitet daran, während du weitermachst.
now:     Aufruf: /subtask <Aufgabe>. Ein Subagent mit dieser Unterhaltung arbeitet daran, während du weitermachst.

English: usage: %s
before:  Gebrauch: %s
now:     Aufruf: %s

English: usage: /rewind [n] · /rewind n conversation, files or both · /rewind undo
before:  Gebrauch: /rewind [n] · /rewind n conversation, files oder both · /rewind undo
now:     Aufruf: /rewind [n] · /rewind n conversation, files oder both · /rewind undo
```

## beenden for stop, anhalten only for pause

```text
English: · the current turn stops and it applies
before:  · die laufende Runde hält an, dann gilt es
now:     · die laufende Runde wird beendet, dann gilt es

English: Nobody finished the sign-in within 15 minutes.
before:  Niemand hat die Anmeldung innerhalb von 15 Minuten beendet.
now:     Niemand hat die Anmeldung innerhalb von 15 Minuten abgeschlossen.

English: OnlyBash goes on without an answer in 0:%02d · any key to wait
before:  OnlyBash macht in 0:%02d ohne Antwort weiter · jede Taste hält es an
now:     OnlyBash macht in 0:%02d ohne Antwort weiter · jede Taste lässt es warten

English: Stop This Session's Work and Leave; the Conversation Is Kept
before:  Arbeit dieser Sitzung anhalten und gehen; die Unterhaltung bleibt
now:     Arbeit dieser Sitzung beenden und gehen; die Unterhaltung bleibt

English: Stop what runs
before:  Anhalten, was läuft
now:     Beenden, was läuft

English: Stopping the session…
before:  Halte die Sitzung an…
now:     Beende die Sitzung…

English: Watch and Stop the Workflows of This Session
before:  Workflows dieser Sitzung verfolgen und anhalten
now:     Workflows dieser Sitzung verfolgen und beenden

English: enter to view · x to stop
before:  enter zeigt · x hält an
now:     enter zeigt · x beendet

English: esc to interrupt · goal-max pauses
before:  esc unterbricht · goal-max pausiert
now:     esc unterbricht · Goal-max hält an

English: esc to stop
before:  esc stoppt
now:     esc beendet

English: esc to stop, then /model for another model
before:  esc hält an, dann /model für ein anderes Modell
now:     esc beendet es, dann /model für ein anderes Modell

English: paused
before:  pausiert
now:     angehalten

English: stopped; the conversation is as it was
before:  angehalten; die Unterhaltung ist wie vorher
now:     beendet; die Unterhaltung ist wie vorher

English: ↑/↓ to select · ctrl+x ctrl+k to stop all agents
before:  ↑/↓ wählt · ctrl+x ctrl+k hält alle Agenten an
now:     ↑/↓ wählt · ctrl+x ctrl+k beendet alle Agenten
```

## a goal is entfernt (cleared); gelöscht is a goal taken off the list

```text
English: Clear this goal?
before:  Dieses Ziel löschen?
now:     Dieses Ziel entfernen?

English: The goal is not cleared.
before:  Das Ziel ist nicht gelöscht.
now:     Das Ziel ist nicht entfernt.
```

## a retry is a new try, not a restart

```text
English: %s (retry %d)
before:  %s (Neustart %d)
now:     %s (neuer Versuch %d)
```

## verzweigen for branch, abzweigen for fork

```text
English: Branch the Conversation Into a New Session and Continue There
before:  Unterhaltung in eine neue Sitzung abzweigen und dort weitermachen
now:     Unterhaltung verzweigen und in der neuen Sitzung weitermachen

English: space to close · ↑/↓ to scroll · c to copy · f to fork
before:  Leertaste schließt · ↑/↓ blättert · c kopiert · f Fork
now:     Leertaste schließt · ↑/↓ blättert · c kopiert · f Abzweig
```

## sende, not schick; the sentence is the same each time

```text
English: No prompts to rewind to. Send one first.
before:  Es gibt noch keine Eingabe zum Zurückspulen. Schick erst eine.
now:     Es gibt noch keine Eingabe zum Zurückspulen. Sende zuerst eine.

English: Nothing to background yet. Send a message first.
before:  Noch nichts für den Hintergrund. Schick erst eine Nachricht.
now:     Noch nichts für den Hintergrund. Sende zuerst eine Nachricht.

English: Nothing to export yet. Send a message first.
before:  Noch nichts zu exportieren. Schick erst eine Nachricht.
now:     Noch nichts zu exportieren. Sende zuerst eine Nachricht.

English: Nothing to fork yet. Send a message first.
before:  Noch nichts zum Abzweigen. Schick erst eine Nachricht.
now:     Noch nichts zum Abzweigen. Sende zuerst eine Nachricht.

English: The mode %s has not reached the server. It stays here and is sent again until it has; a turn that runs now may still be allowed more.
before:  Der Modus %s ist nicht beim Server angekommen. Er bleibt hier und wird erneut geschickt, bis er ankommt; einer laufenden Runde kann noch mehr erlaubt sein.
now:     Der Modus %s ist nicht beim Server angekommen. Er bleibt hier und wird wieder gesendet, bis er ankommt; einer laufenden Runde kann noch mehr erlaubt sein.

English: There is no conversation to give along yet: send a message first.
before:  Es gibt noch keine Unterhaltung zum Mitgeben: Schick erst eine Nachricht.
now:     Es gibt noch keine Unterhaltung zum Mitgeben: Sende zuerst eine Nachricht.

English: send a message to go on, or /goal clear
before:  schick eine Nachricht, dann geht es weiter, oder /goal clear
now:     sende eine Nachricht, dann geht es weiter, oder /goal clear

English: send a message.
before:  schick eine Nachricht.
now:     sende eine Nachricht.
```

## a rule is named the same way each time: %s-Regel

```text
English: %s is already a %s rule in %s.
before:  %s ist schon eine Regel (%s) in %s.
now:     %s ist schon eine %s-Regel in %s.

English: Added %s rule %s to %s, but it %s
before:  Regel (%s) %s in %s eingetragen, aber: %s
now:     %s-Regel %s in %s eingetragen, aber: %s

English: Added %s rule %s to %s. It applies from the next turn.
before:  Regel (%s) %s in %s eingetragen. Sie gilt ab der nächsten Runde.
now:     %s-Regel %s in %s eingetragen. Sie gilt ab der nächsten Runde.
```

## aktualisieren, not Update

```text
English: Start OnlyBash Again on This Conversation, With an Installed Update (also /update)
before:  OnlyBash mit dieser Unterhaltung neu starten, auch nach Update (auch /update)
now:     OnlyBash mit dieser Unterhaltung neu starten, auch als neue Version (auch /update)
```

## Benachrichtigung for notification, Verlauf for transcript

```text
English: No notifications in this session.
before:  Keine Meldungen in dieser Sitzung.
now:     Keine Benachrichtigungen in dieser Sitzung.

English: ctrl+o for the transcript
before:  ctrl+o für das Protokoll
now:     ctrl+o für den Verlauf
```

## zurückspulen for rewind, wiederherstellen for restore

```text
English: Restore conversation
before:  Unterhaltung zurücksetzen
now:     Unterhaltung wiederherstellen

English: Restore files and conversation
before:  Dateien und Unterhaltung zurücksetzen
now:     Dateien und Unterhaltung wiederherstellen

English: Rewind code (snapshots)
before:  Code zurücksetzen (Snapshots)
now:     Code zurückspulen (Snapshots)
```

## only half understood: 'sie' was the conversation, not the prompt

```text
English: Rewound the conversation to before this prompt; it is back in the input.
before:  Die Unterhaltung ist vor diese Eingabe zurückgespult; sie steht wieder im Eingabefeld.
now:     Die Unterhaltung ist vor diese Eingabe zurückgespult; die Eingabe steht wieder im Eingabefeld.

English: Rewound the conversation to before this prompt; it is back in the input. Files changed since then are as the agent left them: /rewind %d both puts them back too.
before:  Die Unterhaltung ist vor diese Eingabe zurückgespult; sie steht wieder im Eingabefeld. Seither geänderte Dateien sind so, wie der Agent sie gelassen hat: /rewind %d both setzt auch sie zurück.
now:     Die Unterhaltung ist vor diese Eingabe zurückgespult; die Eingabe steht wieder im Eingabefeld. Seither geänderte Dateien sind so, wie der Agent sie gelassen hat: /rewind %d both setzt auch sie zurück.

English: Rewound the conversation to before this prompt; it is back in the input. Files the agent changed are not restored.
before:  Die Unterhaltung steht wieder vor dieser Eingabe; sie steht wieder im Eingabefeld. Dateien, die der Agent geändert hat, bleiben geändert.
now:     Die Unterhaltung steht wieder vor dieser Eingabe; die Eingabe steht wieder im Eingabefeld. Dateien, die der Agent geändert hat, bleiben geändert.

English: Summarized the conversation from this prompt · %s → %s tokens. It is back in the input. /rewind undo brings the messages back.
before:  Unterhaltung ab dieser Eingabe zusammengefasst · %s → %s Token. Sie steht wieder im Eingabefeld. /rewind undo holt die Nachrichten zurück.
now:     Unterhaltung ab dieser Eingabe zusammengefasst · %s → %s Token. Die Eingabe steht wieder im Eingabefeld. /rewind undo holt die Nachrichten zurück.

English: this prompt; it is back in the input
before:  dieser Eingabe; sie steht wieder im Eingabefeld
now:     dieser Eingabe; die Eingabe steht wieder im Eingabefeld
```

## only half understood

```text
English: %s · %d remote
before:  %s · %d entfernt
now:     %s · %d auf anderen Rechnern

English: Capabilities
before:  Angebot
now:     Fähigkeiten

English: Scripts this approval pins:
before:  Skripte, für die diese Erlaubnis genau so gilt:
now:     Erlaubt nur mit dem jetzigen Inhalt dieser Skripte:

English: Size %s: up to %s agents, usually about %s model requests. Its agents end after %s turns in all at the latest; a turn is a request, and each long page that they open costs one more. Auto mode's checks come on top.
before:  Größe %s: bis zu %s Agenten, meist etwa %s Anfragen an das Modell. Seine Agenten enden spätestens nach %s Runden zusammen; eine Runde ist eine Anfrage, und jede lange Seite, die sie öffnen, kostet eine mehr. Die Prüfungen des Auto-Modus kommen hinzu.
now:     Größe %s: bis zu %s Agenten, meist etwa %s Anfragen an das Modell. Alle seine Agenten zusammen haben höchstens %s Runden; eine Runde ist eine Anfrage, und jede lange Seite, die sie öffnen, kostet eine mehr. Die Prüfungen des Auto-Modus kommen hinzu.

English: This build has no release notes. See %s
before:  Dieser Bau hat keine Versionshinweise. Siehe %s
now:     Zu dieser Version gibt es hier keine Neuerungen. Siehe %s
```

## keys: enter in small letters in a hint; ↑/↓ bewegt where enter wählt

```text
English: · review · enter to send
before:  · bitte prüfen · Enter sendet
now:     · bitte prüfen · enter sendet

English: ↑/↓ choose file · enter open · tab auto-memory · esc close
before:  ↑/↓ wählt · enter öffnet · tab Notizen · esc schließt
now:     ↑/↓ bewegt · enter öffnet · tab Notizen · esc schließt

English: ↑/↓ choose · enter open · d delete · tab auto-memory · esc close
before:  ↑/↓ wählt · enter öffnet · d löscht · tab eigene Notizen · esc schließt
now:     ↑/↓ bewegt · enter öffnet · d löscht · tab eigene Notizen · esc schließt

English: ↑/↓ to choose · enter to confirm · esc to cancel
before:  ↑/↓ wählt · enter bestätigt · esc bricht ab
now:     ↑/↓ bewegt · enter wählt · esc bricht ab

English: ↑/↓ to select · enter to expand
before:  ↑/↓ wählt · enter klappt auf
now:     ↑/↓ bewegt · enter klappt auf

English: ↑/↓ to select · enter to view
before:  ↑/↓ wählt · enter zeigt
now:     ↑/↓ bewegt · enter zeigt
```

## shorter, so that the footer fits 60 columns; the same word in all three

```text
English: Backgrounded agent (↓ to manage · ctrl+x a to view)
before:  Agent im Hintergrund (↓ verwaltet · ctrl+x a zeigt ihn)
now:     Agent im Hintergrund (↓ öffnet · ctrl+x a zeigt ihn)

English: Running in the background (↓ to manage)
before:  Läuft im Hintergrund (↓ verwaltet)
now:     Läuft im Hintergrund (↓ öffnet)

English: ↓ to manage
before:  ↓ verwalten
now:     ↓ öffnet
```
