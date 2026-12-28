# terminal.py OUT BIN HOME REPO MODE: starts the program in a pseudo-terminal and is a terminal that knows OSC 7501 (MODE status),
# Kitty that does not (MODE kitty), and says what the program wrote for the terminal itself: titles, status, notifications.
import os,pty,re,select,signal,struct,sys,time,fcntl,termios
out,binary,home,repo,mode=sys.argv[1:6]
env={'PATH':os.environ['PATH'],'LANG':'C.UTF-8','HOME':home+'/home','ONLYBASH_HOME':home+'/ob','TERM':'xterm-kitty' if mode=='kitty' else 'xterm-256color'}
pid,fd=pty.fork()
if pid==0:
    os.chdir(repo); os.execve(binary,[binary]+sys.argv[6:],env)
fcntl.ioctl(fd,termios.TIOCSWINSZ,struct.pack('HHHH',32,100,0,0))
log=open(out,'w'); buf=b''; seen=0
SEQ=re.compile(rb'\x1b\](7501;|99;|9;|0;|2;)(.*?)(\x07|\x1b\\)',re.S)
def run(seconds,until=None):
    global buf,seen
    end=time.time()+seconds
    while time.time()<end:
        if select.select([fd],[],[],.2)[0]:
            try: buf+=os.read(fd,65536)
            except OSError: return False
        for m in SEQ.finditer(buf,seen):
            seen=m.end(); text=m[2].decode(errors='replace'); kind={b'7501;':'status      ',b'99;':'notification',b'9;':'OSC 9       '}.get(m[1],'title       ')
            log.write(f"  {kind} {text}\n"); log.flush()
            if m[1]==b'7501;' and text=='?' and mode=='status': os.write(fd,b'\x1b]7501;?\x1b\\')
        if until and until in buf[seen0:]: return True
    return False
def do(what,keys,seconds,until=None):
    global seen0
    seen0=len(buf); log.write(what+'\n'); log.flush(); os.write(fd,keys); run(seconds,until)
seen0=0; log.write('the program starts\n'); run(8)
if b'Do you trust' in buf: do('the folder is trusted',b'y',1); os.write(fd,b'\r'); run(4)
exec(open(home+'/walk.py').read())
os.kill(pid,signal.SIGTERM); run(3); log.close()
