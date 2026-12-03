"""Opt-in PH24-compatible host hardening with a timed independent rollback.

Does not restart Docker, change forwarding rules, rotate SSH keys or reboot.
Run apply only after a new key-based SSH login was verified from another session.
Confirm from a NEW SSH session within five minutes or the changes roll back.
"""
import argparse,json,os,pathlib,shlex,shutil,subprocess,time

STATE=pathlib.Path('/var/lib/jianwei-hardening')
SSH=pathlib.Path('/etc/ssh/sshd_config.d/00-jianwei-hardening.conf')
JAIL=pathlib.Path('/etc/fail2ban/jail.d/99-jianwei-hardening.local')
FW=pathlib.Path('/usr/local/sbin/jianwei-host-firewall')
UNIT=pathlib.Path('/etc/systemd/system/jianwei-host-firewall.service')
SYS=pathlib.Path('/etc/sysctl.d/90-jianwei-hardening.conf')
FILES=[SSH,JAIL,FW,UNIT,SYS]
ROLLBACK_UNIT='jianwei-hardening-rollback'
CHAIN='JW-HOST-INPUT'
SYS_KEYS=['net.ipv4.tcp_syncookies','net.ipv4.conf.all.accept_redirects','net.ipv4.conf.default.accept_redirects','net.ipv4.conf.all.send_redirects','net.ipv4.conf.default.send_redirects','net.ipv6.conf.all.accept_redirects','net.ipv6.conf.default.accept_redirects','kernel.kptr_restrict','kernel.dmesg_restrict']

def run(args,check=True):return subprocess.run(args,check=check,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
def write(path,text,mode=0o600):path.parent.mkdir(parents=True,exist_ok=True);path.write_text(text);path.chmod(mode)
def firewall_script():
 return '''#!/bin/sh
set -eu
for tool in iptables ip6tables; do
 command -v "$tool" >/dev/null || continue
 "$tool" -w -N JW-HOST-INPUT 2>/dev/null || true
 "$tool" -w -F JW-HOST-INPUT
 "$tool" -w -A JW-HOST-INPUT -i lo -j ACCEPT
 "$tool" -w -A JW-HOST-INPUT -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
 "$tool" -w -A JW-HOST-INPUT -m conntrack --ctstate INVALID -j DROP
 if [ "$tool" = ip6tables ]; then "$tool" -w -A JW-HOST-INPUT -p ipv6-icmp -j ACCEPT; else "$tool" -w -A JW-HOST-INPUT -p icmp -j ACCEPT; fi
 # RETURN preserves Fail2ban and existing INPUT rules for allowed services.
 "$tool" -w -A JW-HOST-INPUT -p tcp -m multiport --dports 22,80,443 -j RETURN
 "$tool" -w -A JW-HOST-INPUT -p udp --dport 443 -j RETURN
 "$tool" -w -A JW-HOST-INPUT -j DROP
 "$tool" -w -C INPUT -j JW-HOST-INPUT 2>/dev/null || "$tool" -w -I INPUT 1 -j JW-HOST-INPUT
done
'''

def restore():
 data=json.loads((STATE/'snapshot.json').read_text())
 for item in data['files']:
  p=pathlib.Path(item['path'])
  if item['exists']:shutil.copyfile(STATE/item['backup'],p);p.chmod(item['mode'])
  elif p.exists():p.unlink()
 for tool in ['iptables','ip6tables']:
  while run([tool,'-w','-C','INPUT','-j',CHAIN],False).returncode==0:run([tool,'-w','-D','INPUT','-j',CHAIN])
  run([tool,'-w','-F',CHAIN],False);run([tool,'-w','-X',CHAIN],False)
  previous=data['chains'].get(tool,[])
  if previous:
   run([tool,'-w','-N',CHAIN])
   for line in previous:
    if line.startswith('-A '):run([tool,'-w',*shlex.split(line)])
   if data['hooks'].get(tool):run([tool,'-w','-I','INPUT','1','-j',CHAIN])
 run(['/usr/sbin/sshd','-t']);run(['systemctl','reload','ssh'])
 run(['systemctl','daemon-reload']);run(['fail2ban-client','reload'],False)
 for key,value in data.get('sysctl',{}).items():run(['sysctl','-w',key+'='+value],False)
 if not data['firewall_enabled']:run(['systemctl','disable','jianwei-host-firewall.service'],False)
 (STATE/'pending').unlink(missing_ok=True)
 run(['systemctl','stop',ROLLBACK_UNIT+'.timer'],False)
 print('Hardening rolled back; SSH keys and Docker forwarding were not changed.')

def apply(verified):
 if not verified:raise ValueError('Verify a fresh key-based SSH session first, then pass --ssh-key-verified')
 if run(['/usr/sbin/sshd','-t'],False).returncode:raise ValueError('Existing SSH configuration is invalid')
 if (STATE/'pending').exists():raise ValueError('A hardening change is pending; confirm or roll it back first')
 STATE.mkdir(parents=True,exist_ok=True);STATE.chmod(0o700)
 snapshot={'files':[],'chains':{},'hooks':{},'firewall_enabled':run(['systemctl','is-enabled','jianwei-host-firewall.service'],False).returncode==0,'sysctl':{key:run(['sysctl','-n',key]).stdout.strip() for key in SYS_KEYS}}
 for i,p in enumerate(FILES):
  item={'path':str(p),'exists':p.exists(),'mode':p.stat().st_mode&0o777 if p.exists() else 0o600,'backup':f'before-{i}'}
  if p.exists():shutil.copyfile(p,STATE/item['backup']);(STATE/item['backup']).chmod(0o600)
  snapshot['files'].append(item)
 for tool in ['iptables','ip6tables']:
  if not shutil.which(tool):raise ValueError('IPv4 and IPv6 iptables tools are required')
  snapshot['chains'][tool]=run([tool,'-S',CHAIN],False).stdout.splitlines()
  snapshot['hooks'][tool]=run([tool,'-C','INPUT','-j',CHAIN],False).returncode==0
 write(STATE/'snapshot.json',json.dumps(snapshot,indent=2))
 copy=STATE/'harden_host.py';shutil.copyfile(__file__,copy);copy.chmod(0o700)
 write(STATE/'pending',str(int(time.time())))
 run(['systemd-run','--quiet','--unit='+ROLLBACK_UNIT,'--on-active=5m','/usr/bin/python3',str(copy),'rollback'])
 try:
  write(SSH,'# Keep TCP forwarding for existing ServerBox/private management.\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nPermitRootLogin prohibit-password\nPubkeyAuthentication yes\nPermitEmptyPasswords no\nMaxAuthTries 3\nLoginGraceTime 30\nMaxStartups 10:30:30\nX11Forwarding no\nAllowTcpForwarding yes\nGatewayPorts no\nUseDNS no\n')
  run(['/usr/sbin/sshd','-t']);run(['systemctl','reload','ssh'])
  write(FW,firewall_script(),0o700)
  write(UNIT,'[Unit]\nDescription=Jianwei host input firewall (preserves Docker forwarding)\nAfter=network-pre.target docker.service\nBefore=fail2ban.service\n[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=/usr/local/sbin/jianwei-host-firewall\n[Install]\nWantedBy=multi-user.target\n',0o644)
  run(['systemctl','daemon-reload']);run(['systemctl','enable','--now','jianwei-host-firewall.service'])
  write(JAIL,'[sshd]\nenabled = true\nbackend = systemd\nport = 22\nmaxretry = 5\nfindtime = 600\nbantime = 3600\nbantime.increment = true\nbantime.maxtime = 86400\naction = iptables-multiport[name=sshd, port="22", protocol=tcp]\n')
  run(['fail2ban-client','-t']);run(['systemctl','restart','fail2ban'])
  for _ in range(10):
   if run(['fail2ban-client','ping'],False).returncode==0:break
   time.sleep(1)
  write(SYS,'net.ipv4.tcp_syncookies = 1\nnet.ipv4.conf.all.accept_redirects = 0\nnet.ipv4.conf.default.accept_redirects = 0\nnet.ipv4.conf.all.send_redirects = 0\nnet.ipv4.conf.default.send_redirects = 0\nnet.ipv6.conf.all.accept_redirects = 0\nnet.ipv6.conf.default.accept_redirects = 0\nkernel.kptr_restrict = 2\nkernel.dmesg_restrict = 1\n',0o644)
  run(['sysctl','-p',str(SYS)])
 except Exception:
  restore();raise
 print('Applied; a NEW SSH session must run confirm within five minutes. Timed rollback remains armed.')

def confirm():
 if not (STATE/'pending').exists():raise ValueError('No pending hardening change')
 run(['/usr/sbin/sshd','-t'])
 for tool in ['iptables','ip6tables']:run([tool,'-C','INPUT','-j',CHAIN])
 if 'iptables-multiport' not in run(['fail2ban-client','get','sshd','actions']).stdout:raise ValueError('Fail2ban action was not installed')
 run(['systemctl','stop',ROLLBACK_UNIT+'.timer']);(STATE/'pending').unlink()
 write(STATE/'confirmed.json',json.dumps({'at':int(time.time()),'key_login_verified':True}))
 print('Confirmed from a new SSH session; timed rollback disarmed.')

if __name__=='__main__':
 parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('action',choices=['apply','confirm','rollback']);parser.add_argument('--ssh-key-verified',action='store_true');args=parser.parse_args()
 if os.geteuid()!=0:raise SystemExit('Run as root on the intended host only')
 if args.action=='apply':apply(args.ssh_key_verified)
 elif args.action=='confirm':confirm()
 else:restore()
