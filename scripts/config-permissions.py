"""Repair only the service-owned active configuration, never historical secrets."""
import argparse,os,stat
from pathlib import Path

def ensure(root,repair=False,uid=10001,gid=10001):
    folder=Path(root)/'runtime/twilight';path=folder/'config.toml'
    if folder.is_symlink() or path.is_symlink():raise ValueError('Configuration path must not be a symlink')
    info=path.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_nlink!=1:raise ValueError('Configuration must be one regular file')
    import tomllib
    tomllib.loads(path.read_text())
    changed=folder.stat().st_uid!=uid or folder.stat().st_gid!=gid or stat.S_IMODE(folder.stat().st_mode)!=0o700 or info.st_uid!=uid or info.st_gid!=gid or stat.S_IMODE(info.st_mode)!=0o600
    if changed:
        if not repair:raise ValueError('Active configuration permissions do not match service identity')
        os.chown(folder,uid,gid);folder.chmod(0o700)
        os.chown(path,uid,gid);path.chmod(0o600)
    return {'readable_by_service':True,'corrected':changed}

if __name__=='__main__':
    parser=argparse.ArgumentParser();parser.add_argument('--root',type=Path,default=Path('/srv/emby-cloud'));parser.add_argument('--repair',action='store_true');args=parser.parse_args()
    print(ensure(args.root,args.repair))
