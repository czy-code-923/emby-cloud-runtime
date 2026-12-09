#!/usr/bin/env python3
"""Retain bounded encrypted full snapshots after the writers have resumed."""
import argparse,hashlib,json,os,re,time
from pathlib import Path

NAME=re.compile(r'full-\d{8}T\d{6}Z\.tar\.gz\.age')

def select(files,count,budget,protected=()):
    ordered=sorted(files,key=lambda x:x['name'],reverse=True)
    keep={x['name'] for x in ordered[:2]}|set(protected)
    used=sum(x['size'] for x in ordered if x['name'] in keep)
    for item in ordered:
        if item['name'] in keep:continue
        if len(keep)<count and used+item['size']<=budget:
            keep.add(item['name']);used+=item['size']
    return [x for x in ordered if x['name'] not in keep]

def maintain(root,protect_latest=False,protect_file=None):
    root=Path(root).absolute()
    if root.is_symlink() or root.resolve()!=root or not (root/'VERSION').is_file() or not (root/'compose.yaml').is_file():raise ValueError('Not an installed application root')
    folder=root/'backups';runtime=root/'runtime';cfgpath=runtime/'backup-retention.json'
    if folder.is_symlink() or folder.resolve()!=root/'backups' or runtime.is_symlink():raise ValueError('Backup retention path is unsafe')
    if cfgpath.is_symlink():raise ValueError('Backup retention config is a symlink')
    cfg={'enabled':True,'keep_count':3,'budget_gib':16}|(json.loads(cfgpath.read_text()) if cfgpath.exists() else {})
    if type(cfg['enabled']) is not bool or type(cfg['keep_count']) is not int or not 2<=cfg['keep_count']<=30 or type(cfg['budget_gib']) is not int or not 4<=cfg['budget_gib']<=500:raise ValueError('Invalid backup retention policy')
    if not cfg['enabled']:return {'enabled':False,'removed':0,'bytes':0}
    files=[]
    for p in folder.iterdir():
        if NAME.fullmatch(p.name) and p.is_file() and not p.is_symlink():files.append({'name':p.name,'size':p.stat().st_size})
    ordered=sorted(files,key=lambda x:x['name'],reverse=True)
    marker=runtime/'backup-upgrade-reference.json'
    if marker.is_symlink():raise ValueError('Upgrade reference is a symlink')
    prior=json.loads(marker.read_text()) if marker.exists() else {}
    if protect_latest and ordered:protect_file=ordered[0]['name']
    if protect_file:
        if not NAME.fullmatch(protect_file) or not any(x['name']==protect_file for x in files):raise ValueError('Protected backup not present')
        prior={'file':protect_file}
    protected=[prior['file']] if prior.get('file') else []
    if protected and (not NAME.fullmatch(protected[0]) or not any(x['name']==protected[0] for x in files)):raise ValueError('Upgrade recovery reference is missing')
    removed=select(files,cfg['keep_count'],cfg['budget_gib']*1024**3,protected)
    # Independently verify the two latest complete snapshots and the pinned
    # upgrade snapshot before deleting any history. Unknown/partial files stay.
    proven={x['name'] for x in ordered[:2]}|set(protected)
    if removed:
        for name in proven:
            p=folder/name;side=p.with_name(name+'.sha256')
            if not side.is_file() or side.is_symlink():raise ValueError('Retained snapshot lacks a checksum')
            expected=side.read_text().strip().split()[0]
            with p.open('rb') as stream:actual=hashlib.file_digest(stream,'sha256').hexdigest()
            if not re.fullmatch(r'[a-f0-9]{64}',expected) or actual!=expected:raise ValueError('Retained snapshot checksum failed; history untouched')
    if protect_file:
        marker.write_text(json.dumps(prior));marker.chmod(0o600)
    journal={'at':int(time.time()),'removed':removed,'retained':[x for x in ordered if x not in removed],'protected':protected}
    receipt=runtime/'backup-retention-last.json'
    if receipt.is_symlink():raise ValueError('Retention journal is a symlink')
    receipt.write_text(json.dumps(journal));receipt.chmod(0o600)
    for item in removed:
        p=folder/item['name']
        if p.is_symlink() or p.parent.resolve()!=folder.resolve() or p.stat().st_size!=item['size']:raise ValueError('Snapshot changed during retention; stopped')
        p.unlink();side=p.with_name(p.name+'.sha256')
        if side.is_file() and not side.is_symlink():side.unlink()
    return {'removed':len(removed),'bytes':sum(x['size'] for x in removed),'retained':len(files)-len(removed),'protected':protected}

if __name__=='__main__':
    parser=argparse.ArgumentParser();parser.add_argument('--root',default=str(Path(__file__).resolve().parent.parent));parser.add_argument('--protect-upgrade',action='store_true');parser.add_argument('--protect-file')
    args=parser.parse_args()
    if hasattr(os,'nice'):os.nice(10)
    import fcntl
    with (Path(args.root)/'runtime/.maintenance.lock').open('a') as guard:
        if os.environ.get('EMBY_CLOUD_LOCK_HELD')!='1':fcntl.flock(guard,fcntl.LOCK_EX|fcntl.LOCK_NB)
        print(json.dumps(maintain(args.root,args.protect_upgrade,args.protect_file)))
