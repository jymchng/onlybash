# a line of 200 ms and 10 KB/s to the person, for ssh's ProxyCommand; at most 32 KB wait in it
import os,socket,threading,time,queue
s=socket.create_connection(('127.0.0.1',22)); s.setsockopt(socket.SOL_SOCKET,socket.SO_RCVBUF,4096)
def up():
    while b:=os.read(0,4096): s.sendall(b)
    s.shutdown(1)
q=queue.Queue(64)
def down():
    free=0
    while b:=s.recv(512):
        now=time.monotonic(); free=max(free,now)+len(b)/10240; q.put((free+0.2,b))
        time.sleep(max(0,free-now-0.05))
    q.put((0,b''))
threading.Thread(target=up,daemon=True).start(); threading.Thread(target=down,daemon=True).start()
while True:
    at,b=q.get()
    if not b: break
    time.sleep(max(0,at-time.monotonic())); os.write(1,b)
