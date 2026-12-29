# slow.py LISTEN HOST PORT: a TCP way to a host with 2 s of delay each way, where a fifth of the packets is lost and sent again (1 to 3 s more).
import asyncio,random,sys
random.seed(4)
async def pump(r,w,slow):
    q=asyncio.Queue(); loop=asyncio.get_event_loop()
    async def out():
        last=0
        while True:
            t,b=await q.get(); await asyncio.sleep(max(0,t-loop.time()))
            if b is None: w.close(); return
            w.write(b)
            try: await w.drain()
            except Exception: return
    asyncio.create_task(out()); due=0
    while True:
        try: b=await r.read(65536)
        except Exception: b=b''
        due=max(due,loop.time()+slow+(random.uniform(1,3) if random.random()<.2 else 0)); q.put_nowait((due,b or None))
        if not b: return
async def one(r,w):
    try: r2,w2=await asyncio.open_connection(sys.argv[2],int(sys.argv[3]))
    except Exception: w.close(); return
    await asyncio.gather(pump(r,w2,2),pump(r2,w,2))
async def main(): await (await asyncio.start_server(one,'127.0.0.1',int(sys.argv[1]))).serve_forever()
asyncio.run(main())
