import importlib.util
import json
import os
import shutil
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('doctor', Path(__file__).with_name('doctor.py'))
doctor = importlib.util.module_from_spec(spec)
spec.loader.exec_module(doctor)


class DoctorTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.state = self.root / 'state'
        self.release = self.root / 'releases'
        self.state.mkdir(mode=0o700)
        self.release.mkdir(mode=0o700)
        self.env = self.root / '.env'
        self.env.write_text(f'NBASE_STACK_STATE_ROOT={self.state}\nNBASE_RELEASES_ROOT={self.release}\nNBASE_PUBLIC_ORIGIN=https://console.example.test\nNBASE_API_KEY=never-echo-this-secret\n')
        self.env.chmod(0o600)
        self.services = [{'Service': s, 'State': 'running', 'Health': 'healthy'} for s in ['api', 'postgres', 'project-postgres']]
        self.calls = []

    def runner(self, args, cwd):
        self.calls.append(args)
        output = ''
        if 'version' in args:
            output = '2.39.1'
        elif 'info' in args:
            output = json.dumps(str(self.root))
        elif 'ps' in args:
            output = '\n'.join(json.dumps(x) for x in self.services)
        return subprocess.CompletedProcess(args, 0, output, 'never-echo-this-secret')

    def check(self, preflight=False):
        with patch.object(doctor, 'run', self.runner):
            result = doctor.inspect(self.root, preflight)
        self.assertNotIn('never-echo-this-secret', json.dumps(result))
        return {c['check']: c['status'] for c in result}

    def test_running_and_preflight_are_read_only(self):
        result = self.check()
        self.assertNotIn('fail', result.values())
        self.assertEqual(result['service_api'], 'ok')
        self.assertTrue(all(any(x in cmd for x in ['info', 'version', 'config', 'ps']) for cmd in self.calls))
        self.services = []
        self.assertEqual(self.check()['service_api'], 'fail')
        self.calls = []
        self.assertNotIn('fail', self.check(preflight=True).values())
        self.assertFalse(any('ps' in cmd for cmd in self.calls))

    def test_unsafe_secrets_and_state_permissions(self):
        self.env.chmod(0o644)
        self.assertEqual(self.check()['secret_permissions'], 'fail')
        self.env.chmod(0o600)
        self.state.chmod(0o755)
        self.assertEqual(self.check()['nbase_stack_state_root'], 'fail')
        self.env.rename(self.root / 'secret')
        self.env.symlink_to(self.root / 'secret')
        self.assertEqual(self.check()['secret_permissions'], 'fail')

    def test_unhealthy_and_missing_services(self):
        self.services[0]['Health'] = 'unhealthy'
        self.assertEqual(self.check()['service_api'], 'fail')
        self.services[0]['Health'] = 'starting'
        self.assertEqual(self.check()['service_api'], 'warn')
        with self.env.open('a') as f:
            f.write('NBASE_SUPABASE_STACKS=enabled\nNBASE_EDGE_ENABLED=enabled\n')
        self.assertEqual(self.check()['service_edge'], 'fail')
        self.assertEqual(self.check()['service_supabase-provisioner'], 'fail')

    def test_tunnel_uses_private_compose_and_checks_connector(self):
        with self.env.open('a') as f:
            f.write('NBASE_IP_ACCESS=enabled\nNBASE_TUNNEL_TOKEN_FILE=/private/tunnel.token\n')
        self.services.append({'Service': 'edge', 'State': 'running', 'Health': ''})
        result = self.check()
        self.assertNotIn('ip_http', result)
        self.assertEqual(result['service_cloudflared'], 'fail')
        self.assertTrue(any('compose.cloudflare.yaml' in cmd for cmd in self.calls))
        self.assertFalse(any('compose.ip.yaml' in cmd for cmd in self.calls))
        self.services.append({'Service': 'cloudflared', 'State': 'running', 'Health': ''})
        self.assertEqual(self.check()['service_cloudflared'], 'ok')

    def test_daemon_or_config_failure_does_not_echo_diagnostics(self):
        with patch.object(doctor, 'run', return_value=subprocess.CompletedProcess([], 1, 'secret', 'secret')):
            checks = doctor.inspect(self.root)
        self.assertEqual(next(x for x in checks if x['check'] == 'docker')['status'], 'fail')
        self.assertNotIn('"secret"', json.dumps(checks))
        original = self.runner
        def invalid(args, cwd):
            if 'config' in args:
                return subprocess.CompletedProcess(args, 1, 'never-echo-this-secret', 'never-echo-this-secret')
            return original(args, cwd)
        self.runner = invalid
        self.assertEqual(self.check()['configuration'], 'fail')


class InstallerTests(unittest.TestCase):
    def test_existing_credentials_preserved_and_preflight_gates_start(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = Path(__file__).resolve().parent
            for name in ['install-ubuntu.sh', 'doctor.sh', 'doctor.py', 'compose.ip.yaml']:
                shutil.copy(source / name, root / name)
            state, releases = root / 'state', root / 'releases'
            state.mkdir(mode=0o700)
            releases.mkdir(mode=0o700)
            config = f'NBASE_STACK_STATE_ROOT={state}\nNBASE_RELEASES_ROOT={releases}\nNBASE_PUBLIC_ORIGIN=https://console.example.test\nNBASE_CORE_KEY=fixture-unchanged-key\n'
            (root / '.env').write_text(config)
            fake = root / 'bin'
            fake.mkdir()
            docker = fake / 'docker'
            docker.write_text(r"""#!/usr/bin/env python3
import json, pathlib, sys
root=pathlib.Path(__file__).resolve().parent.parent
args=sys.argv[1:]
with (root/'calls').open('a') as f:f.write(' '.join(args)+'\n')
if 'version' in args:print('2.39.1')
if 'info' in args:print(json.dumps(str(root)))
""")
            docker.chmod(0o755)
            curl = fake / 'curl'
            curl.write_text('#!/bin/sh\nexit 0\n')
            curl.chmod(0o755)
            env = dict(os.environ, PATH=str(fake) + os.pathsep + os.environ['PATH'])
            command = ['bash', str(root / 'install-ubuntu.sh'), 'console.example.test', 'admin@example.test']
            result = subprocess.run(command, env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual((root / '.env').read_text(), config)
            self.assertEqual((root / '.env').stat().st_mode & 0o777, 0o600)
            self.assertNotIn('fixture-unchanged-key', result.stdout + result.stderr)
            self.assertIn('up --build -d', (root / 'calls').read_text())
            ip_command=['bash',str(root/'install-ubuntu.sh'),'--ip','192.0.2.10']
            result=subprocess.run(ip_command,env=env,capture_output=True,text=True)
            self.assertEqual(result.returncode,0,result.stdout+result.stderr)
            updated=(root/'.env').read_text()
            self.assertIn('NBASE_CORE_KEY=fixture-unchanged-key',updated)
            self.assertIn('NBASE_PUBLIC_ORIGIN=http://192.0.2.10',updated)
            self.assertIn('NBASE_IP_ACCESS=enabled',updated)
            self.assertIn('-f compose.yaml -f compose.ip.yaml', (root/'calls').read_text())
            (root / 'calls').unlink()
            # Old Compose is rejected by doctor before any deployment command.
            docker.write_text(docker.read_text().replace("print('2.39.1')", "print('2.20.0')"))
            result = subprocess.run(command, env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn('up --build -d', (root / 'calls').read_text())


if __name__ == '__main__':
    unittest.main()
