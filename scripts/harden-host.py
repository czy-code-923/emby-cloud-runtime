"""PH24 host safeguards: local-container ingress and Docker live restore.

Explicit root CLI only. Does not change SSH, host INPUT policy, images, cloud
authorization, container limits or applications. Rules touch owned bridges only.
"""
import argparse
import ipaddress
import json
import os
from pathlib import Path
import subprocess


def run(args, **kwargs):
    return subprocess.check_output(args, timeout=30, stderr=subprocess.DEVNULL, text=True, **kwargs)


def ingress():
    ids=run(['docker','network','ls','-q']).split()
    networks=json.loads(run(['docker','network','inspect',*ids])) if ids else []
    subnets=[]
    for network in networks:
        if (network.get('Labels') or {}).get('com.docker.compose.project') not in ('emby-cloud','jianwei-media'):
            continue
        if network.get('Driver')!='bridge':
            continue
        for value in network.get('IPAM',{}).get('Config') or []:
            if value.get('Subnet'):
                subnets.append(ipaddress.ip_network(value['Subnet'],strict=True))
    installed=[]
    for version,tool in [(4,'iptables'),(6,'ip6tables')]:
        values=sorted({str(n) for n in subnets if n.version==version})
        if not values:
            continue
        routes=json.loads(run(['ip','-'+str(version),'-j','route','show','default']))
        interfaces=sorted({row['dev'] for row in routes if row.get('dev')})
        if not interfaces:
            raise ValueError('No WAN interface; preserve existing rules')
        chain='JW-DOCKER-INGRESS'
        # Restore only our chain in one transaction; keep Docker and Fail2ban.
        rules=['*filter',':'+chain+' - [0:0]','-F '+chain,
               '-A '+chain+' -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN']
        for interface in interfaces:
            if not interface.replace('-','').replace('_','').replace('.','').isalnum():
                raise ValueError('Invalid network interface')
            for subnet in values:
                rules.append('-A '+chain+' -i '+interface+' -d '+subnet+' -m conntrack --ctstate NEW -j DROP')
        rules+=['-A '+chain+' -j RETURN','COMMIT','']
        run([tool+'-restore','-w','5','--noflush'],input='\n'.join(rules))
        probe=subprocess.run([tool,'-w','5','-C','DOCKER-USER','-j',chain],capture_output=True)
        if probe.returncode:
            run([tool,'-w','5','-I','DOCKER-USER','1','-j',chain])
        installed.append({'ip_version':version,'owned_subnets':len(values),'wan_interfaces':interfaces})
    return installed


def atomic(path,content,mode=0o600):
    if path.is_symlink() or (path.exists() and path.stat().st_nlink!=1):
        raise ValueError('Unsafe host configuration path')
    temporary=path.with_name(path.name+'.jianwei-new')
    fd=os.open(temporary,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,mode)
    try:
        with os.fdopen(fd,'w') as stream:
            stream.write(content);stream.flush();os.fsync(stream.fileno())
        os.replace(temporary,path)
    finally:
        temporary.unlink(missing_ok=True)


def apply():
    root=Path('/etc/docker');root.mkdir(exist_ok=True)
    path=root/'daemon.json'
    if path.is_symlink():raise ValueError('Unsafe Docker configuration')
    before=path.read_text() if path.exists() else None
    config=json.loads(before) if before else {}
    config['live-restore']=True
    candidate=root/'daemon.jianwei-validate.json'
    atomic(candidate,json.dumps(config,indent=2)+'\n')
    try:run(['dockerd','--validate','--config-file',str(candidate)])
    finally:candidate.unlink(missing_ok=True)
    ids=run(['docker','ps','-q']).split()
    previous={x['Id']:x['State']['Pid'] for x in json.loads(run(['docker','inspect',*ids]))} if ids else {}
    atomic(path,json.dumps(config,indent=2)+'\n')
    try:
        run(['systemctl','reload','docker.service'])
        if run(['docker','info','--format','{{.LiveRestoreEnabled}}']).strip()!='true':
            raise RuntimeError('Docker did not apply live restore')
    except Exception:
        if before is None:path.unlink(missing_ok=True)
        else:atomic(path,before)
        run(['systemctl','reload','docker.service'])
        raise
    current={x['Id']:x['State']['Pid'] for x in json.loads(run(['docker','inspect',*ids]))} if ids else {}
    if current!=previous:raise RuntimeError('Container incarnation changed during reload')
    helper=Path('/usr/local/lib/jianwei-host');helper.mkdir(exist_ok=True,parents=True)
    atomic(helper/'harden.py',Path(__file__).read_text(),0o750)
    units=Path('/etc/systemd/system')
    atomic(units/'jianwei-docker-ingress.service',
           '[Unit]\nDescription=Restrict WAN ingress to private Jianwei Docker bridges\nWants=docker.service\nAfter=docker.service network-online.target\n[Service]\nType=oneshot\nExecStart=/usr/bin/python3 /usr/local/lib/jianwei-host/harden.py ingress\nTimeoutStartSec=45\nNoNewPrivileges=true\nUMask=0077\n')
    atomic(units/'jianwei-docker-ingress.timer',
           '[Unit]\nDescription=Refresh private Jianwei bridge ingress\n[Timer]\nOnBootSec=30s\nOnUnitInactiveSec=5min\nUnit=jianwei-docker-ingress.service\n[Install]\nWantedBy=timers.target\n')
    run(['systemctl','daemon-reload'])
    result=ingress()
    run(['systemctl','enable','--now','jianwei-docker-ingress.timer'])
    return {'live_restore':True,'containers_restarted':False,'ingress':result}


if __name__=='__main__':
    parser=argparse.ArgumentParser();parser.add_argument('action',choices=['apply','ingress']);args=parser.parse_args()
    if os.geteuid()!=0:raise SystemExit('Host root required')
    os.umask(0o077)
    try:print(json.dumps(apply() if args.action=='apply' else ingress()))
    except Exception as error:raise SystemExit('Host safeguards deferred: '+type(error).__name__) from None
