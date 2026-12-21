# Console translations (DDPortugal NFR-12)

`pt.json` maps the console's English text to European Portuguese; `../i18n.ts` swaps it in on the page when a
person picks Português in the top bar. Text missing from `pt.json` simply stays in English.

To add new text after changing pages:

1. `python3 extract_strings.py` (from `web/console/src`) rewrites `en-strings.json`.
2. Copy `en-strings.json` as `en.json` and the current `pt.json` next to `translate_with_ollama.py` on a host with
   Ollama (it uses gemma4:26b on localhost:11435) and run it; it translates only the missing strings.
3. Copy `pt.json` back, read through the new entries, and drop any that are code rather than text.
