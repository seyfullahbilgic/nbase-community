#!/usr/bin/env python3
"""Build an operator-reviewed release bundle from an exact official Git commit.
Requires a clean checkout and PyYAML (Ubuntu package python3-yaml).
Does not activate the release or edit deployment secrets.
"""
import argparse, hashlib, json, pathlib, re, shutil, subprocess
p=argparse.ArgumentParser()
p.add_argument('checkout',type=pathlib.Path)
p.add_argument('commit')
p.add_argument('release_root',type=pathlib.Path)
a=p.parse_args()
if not re.fullmatch('[0-9a-f]{40}',a.commit):p.error('exact 40-character commit required')
repo=a.checkout.resolve()
def git(*args):return subprocess.check_output(['git','-C',str(repo),*args],text=True).strip()
if git('rev-parse','HEAD')!=a.commit or git('status','--porcelain'):p.error('checkout must be clean and at the exact commit')
remote=git('remote','get-url','origin').removesuffix('.git').rstrip('/')
if remote not in ('https://github.com/supabase/supabase','git@github.com:supabase/supabase'):p.error('expected official Supabase origin')
import yaml
source=repo/'docker'
config=yaml.safe_load((source/'docker-compose.yml').read_text())
# The controller validates topology, image pins and mounts again before use.
required={'db','studio','api-gw','auth','rest','realtime','storage','imgproxy','meta','functions','supavisor'}
if set(config['services'])!=required:p.error('upstream topology changed; controller review required')
root=a.release_root.resolve();root.mkdir(parents=True,exist_ok=True)
target=root/a.commit
if target.exists():p.error('release bundle already exists')
target.mkdir(mode=0o700)
try:
 shutil.copy2(repo/'LICENSE',target/'LICENSE')
 shutil.copy2(source/'docker-compose.yml',target/'docker-compose.yml')
 shutil.copytree(source/'volumes',target/'volumes',symlinks=True)
 for f in target.rglob('*'):
  if f.is_symlink():raise ValueError('release may not contain symlinks')
 (target/'compose.json').write_text(json.dumps(config,indent=2)+'\n')
 files={f.relative_to(target).as_posix():hashlib.sha256(f.read_bytes()).hexdigest() for f in sorted(target.rglob('*')) if f.is_file()}
 manifest={'repository':'https://github.com/supabase/supabase','commit':a.commit,'files':files}
 raw=(json.dumps(manifest,indent=2)+'\n').encode();(target/'manifest.json').write_bytes(raw)
 print('Review bundle, then merge this entry into NBASE_RELEASE_MANIFESTS in .env:')
 print(json.dumps({a.commit:hashlib.sha256(raw).hexdigest()}))
except Exception:
 shutil.rmtree(target)
 raise
