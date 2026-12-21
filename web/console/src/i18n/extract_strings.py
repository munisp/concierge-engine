# Lists the English text in the console's pages (JSX text, placeholders, titles, labels, quoted sentences)
# into i18n/en-strings.json, keyed the way i18n.ts looks text up. Run from web/console/src.
import glob, json, re

def core(t):
    t = " ".join(t.split())
    prev = None
    while prev != t:
        prev = t
        t = re.sub(r'^[\s(\[:·—–\-,;/|)]+', '', t)
        t = re.sub(r'[\s(\[:·—–\-,;/|]+$', '', t)
    return t

out = set()
for f in sorted(glob.glob("**/*.tsx", recursive=True)):
    s = open(f).read()
    for m in re.finditer(r'(?<=[>}])([^<>{}]+)(?=[<{])', s):
        raw = m.group(1)
        if re.search(r'=>|&&|\|\||\?\s|;\s*$|^\s*\)|\bconst\b|\breturn\b', raw):
            continue
        t = core(raw)
        if re.search(r'[A-Za-z]{2}', t) and re.search(r'[a-z]', t) and not re.match(r'^[a-z_.]+$', t) and len(t) < 400:
            out.add(t)
    for m in re.finditer(r'(?:placeholder|title|aria-label|alt)="([^"]{2,})"', s):
        out.add(core(m.group(1)))
    for m in re.finditer(r'"([A-Z][a-z\']+(?: [^"\n]*)?)"', s):
        t = m.group(1)
        if (" " in t or re.match(r"^[A-Z][a-z]+$", t)) and not re.search(r'[{}=;]|\.tsx', t):
            out.add(core(t))
    for m in re.finditer(r'`([A-Z][^`]*)`', s):
        for part in re.split(r'\$\{[^}]*\}', m.group(1)):
            t = core(part)
            if " " in t and re.search(r'[a-z]{2}', t):
                out.add(t)
json.dump(sorted(x for x in out if x and not any(c in x for c in '`"$;')), open("i18n/en-strings.json", "w"),
          ensure_ascii=False, indent=0)
