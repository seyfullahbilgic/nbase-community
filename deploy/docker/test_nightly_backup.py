import datetime as dt
import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
from zoneinfo import ZoneInfo

spec = importlib.util.spec_from_file_location('nightly', Path(__file__).with_name('nightly-backup.py'))
n = importlib.util.module_from_spec(spec)
spec.loader.exec_module(n)


class NightlySafetyTests(unittest.TestCase):
    def test_window_never_catches_up_during_day(self):
        for hour in range(24):
            now = dt.datetime(2026, 11, 8, hour, 30, tzinfo=ZoneInfo('Europe/Istanbul'))
            self.assertEqual(n.in_window(now), hour == 3)

    def test_active_operation_blocks_entire_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            project = Path(tmp) / '689872ad-ce7a-45a2-a1dc-16ff34aeb23a'
            project.mkdir()
            (project / 'state.json').write_text('{"operation_status":"running","status":"provisioning"}')
            with patch.object(n, 'ROOT', Path(tmp)):
                with self.assertRaisesRegex(RuntimeError, 'operation active'):
                    n.projects()

    def test_stopped_projects_are_not_started(self):
        with tempfile.TemporaryDirectory() as tmp:
            project = Path(tmp) / '689872ad-ce7a-45a2-a1dc-16ff34aeb23a'
            project.mkdir()
            (project / 'state.json').write_text('{"status":"stopped"}')
            with patch.object(n, 'ROOT', Path(tmp)):
                self.assertEqual(n.projects(), [])

    def test_missing_target_fails_before_network_access(self):
        with patch.object(n.urllib.request, 'urlopen') as urlopen:
            with self.assertRaisesRegex(RuntimeError, 'HTTPS R2 endpoint'):
                n.remote_size({})
            urlopen.assert_not_called()

    def test_s3_uses_the_operator_configured_bucket_and_endpoint(self):
        config = {
            'NBASE_BACKUP_S3_ENDPOINT': 'https://s3.example.test/',
            'NBASE_BACKUP_S3_BUCKET': 'test-backups',
            'NBASE_BACKUP_S3_ACCESS_KEY': 'fixture-access',
            'NBASE_BACKUP_S3_SECRET_KEY': 'fixture-secret',
        }
        with patch.object(n.urllib.request, 'urlopen') as urlopen:
            urlopen.return_value.__enter__.return_value.read.return_value = b'<ListBucketResult />'
            self.assertEqual(n.remote_size(config), 0)
            request = urlopen.call_args.args[0]
            self.assertEqual(request.full_url, 'https://s3.example.test/test-backups?list-type=2&max-keys=1000')

    def test_check_has_no_service_mutations(self):
        config = {'NBASE_BACKUP_KEY': 'ab' * 32}
        with patch.object(n, 'envfile', return_value=config), patch.object(n, 'projects', return_value=['fixture']), patch.object(n, 'estimate', return_value=100), patch.object(n, 'remote_size', return_value=0), patch.object(n.shutil, 'disk_usage', return_value=type('Disk', (), {'free': 10**10})()), patch.object(n, 'api', return_value={'status': 'ready'}) as api, patch.object(n, 'command') as command:
            n.main(True)
            command.assert_not_called()
            self.assertEqual(api.call_args.args, (config, 'fixture'))

    def test_quota_failure_precedes_backup_request(self):
        config = {'NBASE_BACKUP_KEY': 'ab' * 32}
        with patch.object(n, 'envfile', return_value=config), patch.object(n, 'projects', return_value=['fixture']), patch.object(n, 'estimate', return_value=100), patch.object(n, 'remote_size', return_value=n.LIMIT), patch.object(n, 'api') as api:
            with self.assertRaisesRegex(RuntimeError, 'budget exceeded'):
                n.main(False)
            api.assert_not_called()


if __name__ == '__main__':
    unittest.main()
