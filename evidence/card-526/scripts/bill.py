# bill.py PORT DIR: a stand-in provider that keeps its own bill, in Anthropic's shape (/v1/messages) and OpenAI's (/v1/chat/completions).
# One thread. A user message that holds @@[step, ...] says what the replies are: {"calls":[[name,{args}],..]} or {"text":..}, with
# "out" (output tokens), "think" (of these, reasoning), "sleep" s, "break" (the stream is cut once), "err" (status, once). Other requests are of
# OnlyBash itself: the judge, hooks, titles, recaps, summaries. DIR/bill has a JSON line for each answer: what it costs, in DIR/prices' rates.
import asyncio, hashlib, json, math, re, sys, time
PORT, D = int(sys.argv[1]), sys.argv[2]
PER = 3.3  # bytes for a token, so that OnlyBash's guess of 4 is wrong
RATE = {"big": (3, 15, .3, 3.75, 6), "small": (1, 5, .1, 1.25, 2)}  # input, output, cache read, write 5m, write 1h
SEARCH = .01
cache, once = {}, set()
def toks(s): return math.ceil(len(s.encode()) / PER)
def rate(m): return RATE["small" if "small" in m else "big"]
def bill(m, kind, i, o, r=0, w5=0, w1=0, think=0, searches=0, lost=False, what=""):
    p = rate(m); usd = (i*p[0] + o*p[1] + r*p[2] + w5*p[3] + w1*p[4]) / 1e6 + searches*SEARCH
    with open(D + "/bill", "a") as f:
        f.write(json.dumps(dict(model=m, kind=kind, input=i, output=o, read=r, w5=w5, w1=w1, think=think, searches=searches, lost=lost, usd=usd, what=what, t=time.time())) + "\n")
def text(m):
    c = m.get("content") or ""
    if isinstance(c, str): return c
    return "\n".join(p.get("text") or "" for p in c if p.get("type") == "text")
def isuser(m): return m["role"] == "user" and not (isinstance(m.get("content"), list) and any(p.get("type") == "tool_result" for p in m["content"]))
def plan(r):
    ms = [m for m in r["messages"] if m["role"] != "system"]
    sysm = json.dumps(r.get("system") or "") + "".join(text(m) for m in r["messages"] if m["role"] == "system")
    last = text(ms[-1]) if ms else ""
    names = [t.get("name") or t.get("function", {}).get("name") for t in r.get("tools") or []]
    if any(str(t.get("type", "")).startswith("web_search") for t in r.get("tools") or []): return "search", {"text": "Found it.", "searches": 2}
    if "call_to_judge" in last or "call_to_judge" in sysm: return "judge", {"text": '{"decision":"allow"}'}
    if '"met"' in last: return "goal", {"text": '{"met": true, "limit": false, "reason": "done"}'}
    if '"ok"' in sysm and not names: return "hook", {"text": '{"ok": true}'}
    at = next((i for i in range(len(ms)-1, -1, -1) if isuser(ms[i]) and "@@[" in text(ms[i])), None)
    # A request of OnlyBash itself comes behind the conversation and has no steps of its own.
    if at is not None and (isuser(ms[-1]) and at != len(ms)-1 and not re.search("task-notification|system-reminder|<background", last)): at = None
    if at is None or not names:
        kind = "summary" if "summar" in last.lower() or "summar" in sysm.lower() and not names else "title" if "title" in (last + sysm).lower() and not names else "other"
        return kind, {"text": '{"title": "A short title"}' if kind == "title" else "All is done as asked."}
    if "submit_verdict" in names or "hook" in "".join(names): pass
    u = text(ms[at]); steps, _ = json.JSONDecoder().raw_decode(u[u.index("@@[")+2:])
    n = sum(m["role"] == "assistant" for m in ms[at+1:])
    return "turn", steps[n] if n < len(steps) else {"text": "Heard."}
class Gone(Exception): pass
async def handle(rd, wr):
    try:
        while True:
            head = await rd.readuntil(b"\r\n\r\n")
            line, *hs = head.decode().split("\r\n"); method, path, _ = line.split(" ")
            n = next((int(h.split(":")[1]) for h in hs if h.lower().startswith("content-length")), 0)
            body = await rd.readexactly(n) if n else b""
            await serve(method, path.split("?")[0], body, wr)
    except (asyncio.IncompleteReadError, ConnectionError, Gone): pass
    finally: wr.close()
async def out(wr, code, o):
    b = json.dumps(o).encode()
    wr.write(f"HTTP/1.1 {code} X\r\nContent-Type: application/json\r\nContent-Length: {len(b)}\r\n\r\n".encode() + b); await wr.drain()
async def serve(method, path, body, wr):
    if method == "GET": return await out(wr, 200, {"object": "list", "data": [{"id": m, "object": "model", "type": "model"} for m in ("big-1", "small-1")]})
    r = json.loads(body); anthropic = path.endswith("/messages"); m = r["model"]
    if path.endswith("count_tokens"): return await out(wr, 200, {"input_tokens": toks(body.decode())})
    kind, step = plan(r)
    key = hashlib.md5(json.dumps(r["messages"][-1]).encode()).hexdigest()
    if step.get("err") and key not in once:
        once.add(key); return await out(wr, step["err"], {"type": "error", "error": {"type": "overloaded_error", "message": "Overloaded"}})
    # The prompt as the provider counts it: tools, system, messages, by blocks.
    blocks = [(json.dumps(t), t.get("cache_control")) for t in r.get("tools") or []]
    s = r.get("system"); blocks += [(json.dumps(b), b.get("cache_control")) for b in s] if isinstance(s, list) else [(s, None)] if s else []
    for x in r["messages"]:
        c = x.get("content")
        blocks += [(x["role"] + json.dumps(p), p.get("cache_control")) for p in c] if isinstance(c, list) else [(json.dumps(x), None)]
    h, cum, marks, hit, now = hashlib.md5(m.encode()), 0, [], 0, time.time()
    for b, cc in blocks:
        b = re.sub(r', "cache_control": \{[^}]*\}', "", b); h.update(b.encode()); cum += toks(b); d = h.hexdigest()
        if cache.get(d, 0) > now: hit = cum
        if cc or not anthropic: marks.append((d, cum, (cc or {}).get("ttl", "5m")))
    total, w5, w1, seen = cum, 0, 0, hit
    for d, c, ttl in marks:
        if c > seen:
            if ttl == "1h": w1 += c - seen
            else: w5 += c - seen
            seen = c
        cache[d] = now + (3600 if ttl == "1h" else 300)
    if not anthropic: w5 = w1 = 0; hit = hit // 128 * 128 if hit < total else (total-1) // 128 * 128
    fresh = total - hit - w5 - w1
    calls, txt = step.get("calls") or [], step.get("text", ""); think = step.get("think", 0)
    o = step.get("out") or toks(txt + json.dumps(calls)) + think; what = kind + ": " + re.sub(r"\s+", " ", text(r["messages"][-1]))[:70]
    if step.get("sleep"): await asyncio.sleep(step["sleep"])
    cut = step.get("break") and key not in once; once.add(key)
    ids = [f"toolu_{key[:8]}_{i}" for i in range(len(calls))]; ev = []
    if anthropic:
        us = {"input_tokens": fresh, "output_tokens": 1, "cache_read_input_tokens": hit, "cache_creation_input_tokens": w5 + w1, "cache_creation": {"ephemeral_5m_input_tokens": w5, "ephemeral_1h_input_tokens": w1}}
        ev = [{"type": "message_start", "message": {"id": "msg_1", "type": "message", "role": "assistant", "model": m, "content": [], "usage": us}},
              {"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}, {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": txt}}]
        if cut:
            bill(m, kind, fresh, 1, hit, w5, w1, lost=True, what=what)
        else:
            ev += [{"type": "content_block_stop", "index": 0}]
            for i, (name, a) in enumerate(calls):
                ev += [{"type": "content_block_start", "index": i+1, "content_block": {"type": "tool_use", "id": ids[i], "name": name, "input": {}}}, {"type": "content_block_delta", "index": i+1, "delta": {"type": "input_json_delta", "partial_json": json.dumps(a)}}, {"type": "content_block_stop", "index": i+1}]
            ev += [{"type": "message_delta", "delta": {"stop_reason": "tool_use" if calls else "end_turn"}, "usage": {"output_tokens": o, **({"server_tool_use": {"web_search_requests": step["searches"]}} if step.get("searches") else {})}}, {"type": "message_stop"}]
        sse = "".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in ev)
    else:
        us = {"prompt_tokens": total, "completion_tokens": o, "total_tokens": total + o, "prompt_tokens_details": {"cached_tokens": hit}, "completion_tokens_details": {"reasoning_tokens": think}}
        base = {"id": "x", "object": "chat.completion.chunk", "model": m}
        ev = [{**base, "choices": [{"index": 0, "delta": {"role": "assistant", "content": txt, **({"tool_calls": [{"index": i, "id": ids[i], "type": "function", "function": {"name": c[0], "arguments": json.dumps(c[1])}} for i, c in enumerate(calls)]} if calls and not cut else {})}}]}]
        if cut: bill(m, kind, fresh, 1, hit, lost=True, what=what)
        else: ev += [{**base, "choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls" if calls else "stop"}]}, {**base, "choices": [], "usage": us}]
        sse = "".join(f"data: {json.dumps(e)}\n\n" for e in ev) + ("" if cut else "data: [DONE]\n\n")
        if not cut and not r.get("stream"):
            bill(m, kind, fresh, o, hit, think=think, what=what)
            return await out(wr, 200, {"id": "x", "object": "chat.completion", "model": m, "usage": us, "choices": [{"index": 0, "finish_reason": "tool_calls" if calls else "stop", "message": {"role": "assistant", "content": txt, **({"tool_calls": [{"id": ids[i], "type": "function", "function": {"name": c[0], "arguments": json.dumps(c[1])}} for i, c in enumerate(calls)]} if calls else {})}}]})
    if not cut: bill(m, kind, fresh, o, hit, w5, w1, think, step.get("searches", 0), what=what)
    b = sse.encode()
    wr.write(f"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: {len(b) + (99 if cut else 0)}\r\n\r\n".encode() + b); await wr.drain()
    if cut: raise Gone()
async def main():
    s = await asyncio.start_server(handle, "127.0.0.1", PORT, limit=1 << 26)
    async with s: await s.serve_forever()
asyncio.run(main())
