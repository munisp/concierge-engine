import json, urllib.request, re, sys, time
src = json.load(open("en.json"))
out = {}
try:
    out = json.load(open("pt.json"))
except Exception:
    pass
todo = [s for s in src if s not in out]
SYS = ("You translate the user interface of a chauffeur and concierge booking console into European Portuguese "
       "(Portugal, not Brazil: use 'reserva', 'motorista', 'telemóvel', 'utilizador', 'guardar', 'ecrã', tu/você neutral formal style). "
       "Keep product names, codes, placeholders like {x}, currency codes, units and punctuation. "
       "Keep the same capitalisation style. Reply ONLY with a JSON object mapping each English string to its translation.")
def ask(batch):
    body = {"model": "gemma4:26b", "stream": False, "format": "json", "options": {"temperature": 0.1, "num_ctx": 16384},
            "messages": [{"role": "system", "content": SYS},
                         {"role": "user", "content": json.dumps(batch, ensure_ascii=False)}]}
    req = urllib.request.Request("http://localhost:11435/api/chat", data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    r = json.load(urllib.request.urlopen(req, timeout=900))
    return json.loads(r["message"]["content"])
B = 30
for i in range(0, len(todo), B):
    batch = todo[i:i+B]
    for attempt in range(3):
        try:
            got = ask(batch)
            for k in batch:
                v = got.get(k)
                if isinstance(v, str) and v.strip():
                    out[k] = v
            break
        except Exception as e:
            print("retry", i, e, flush=True); time.sleep(5)
    json.dump(out, open("pt.json", "w"), ensure_ascii=False, indent=0)
    print(f"{len(out)}/{len(src)}", flush=True)
print("DONE", flush=True)
