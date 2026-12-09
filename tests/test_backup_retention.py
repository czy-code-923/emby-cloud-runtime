import hashlib,importlib.util,tempfile,unittest,os,json
from pathlib import Path

spec=importlib.util.spec_from_file_location('backup_retention',Path(__file__).resolve().parents[1]/'scripts/backup-retention.py')
retention=importlib.util.module_from_spec(spec);spec.loader.exec_module(retention)

class BackupRetentionTests(unittest.TestCase):
    def fixture(self,root):
        (root/'backups').mkdir();(root/'runtime').mkdir();(root/'VERSION').write_text('0.20.39');(root/'compose.yaml').write_text('services: {}')
        names=[]
        for i in range(1,7):
            name=f'full-2026120{i}T000000Z.tar.gz.age';p=root/'backups'/name;p.write_bytes(bytes([i])*10)
            p.with_name(name+'.sha256').write_text(hashlib.sha256(p.read_bytes()).hexdigest()+'  '+name)
            names.append(name)
        return names

    def test_only_old_snapshots_removed_and_upgrade_reference_survives(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();names=self.fixture(root)
            (root/'backups'/'manual.archive').write_text('keep');(root/'backups'/'partial.tar.age.partial').write_text('keep')
            result=retention.maintain(root,protect_file=names[0])
            self.assertEqual(result['removed'],3)
            self.assertEqual({p.name for p in (root/'backups').glob('*.age')},{names[0],names[4],names[5]})
            self.assertTrue((root/'backups'/'manual.archive').exists())
            self.assertTrue((root/'backups'/'partial.tar.age.partial').exists())

    def test_invalid_retained_snapshot_preserves_entire_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();names=self.fixture(root);(root/'backups'/names[-1]).write_bytes(b'broken')
            with self.assertRaises(ValueError):retention.maintain(root)
            self.assertEqual(len(list((root/'backups').glob('*.age'))),6)

    def test_future_daily_backup_does_not_remove_pinned_upgrade(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();names=self.fixture(root);retention.maintain(root,protect_file=names[0])
            p=root/'backups'/'full-20261207T000000Z.tar.gz.age';p.write_bytes(b'new');p.with_name(p.name+'.sha256').write_text(hashlib.sha256(b'new').hexdigest())
            retention.maintain(root)
            self.assertTrue((root/'backups'/names[0]).exists());self.assertTrue(p.exists())

    def test_single_snapshot_replaces_pin_only_after_validating_latest(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();names=self.fixture(root)
            (root/'runtime/backup-retention.json').write_text(json.dumps({'keep_count':1}))
            marker=root/'runtime/backup-upgrade-reference.json';marker.write_text(json.dumps({'file':names[0]}))
            newest=root/'backups'/names[-1];newest.write_bytes(b'broken')
            with self.assertRaises(ValueError):retention.maintain(root)
            self.assertEqual(json.loads(marker.read_text())['file'],names[0])
            newest.write_bytes(bytes([6])*10)
            result=retention.maintain(root)
            self.assertEqual(result['retained'],1)
            self.assertEqual(json.loads(marker.read_text())['file'],names[-1])

    def test_two_recovery_points_override_small_capacity_budget(self):
        files=[{'name':f'full-2026120{i}T000000Z.tar.gz.age','size':10} for i in range(1,5)]
        removed=retention.select(files,3,1)
        self.assertEqual({x['name'] for x in removed},{files[0]['name'],files[1]['name']})

    @unittest.skipUnless(os.name=='posix','Uses actual flock semantics')
    def test_staging_keeps_two_latest_current_version_and_all_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();folder=root/'staging';folder.mkdir();(root/'status.json').write_text('{"phase":"succeeded"}')
            (root/'history').mkdir();(root/'history/recovery').write_text('keep')
            names=[]
            for i,version in enumerate(['0.20.39','0.20.38','0.20.41','0.20.40'],1):
                p=folder/f'2026120{i}T000000Z-abcdef';p.mkdir();(p/'release.json').write_text(json.dumps({'version':version}));(p/'image.tar.gz').write_bytes(b'payload');names.append(p.name)
            manual=folder/'manual';manual.mkdir();(manual/'private').write_text('keep')
            result=retention.clean_staging(root,'0.20.39')
            self.assertEqual(result['removed'],1);self.assertFalse((folder/names[1]).exists());self.assertTrue((folder/names[0]).exists())
            self.assertTrue((root/'history/recovery').exists());self.assertTrue(manual.exists())

    @unittest.skipUnless(os.name=='posix','Uses actual flock semantics')
    def test_staging_never_runs_during_active_update(self):
        import fcntl
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();(root/'staging').mkdir();(root/'status.json').write_text('{"phase":"succeeded"}')
            with (root/'update.lock').open('a') as guard:
                fcntl.flock(guard,fcntl.LOCK_EX|fcntl.LOCK_NB)
                self.assertEqual(retention.clean_staging(root)['skipped'],'update lock held')
            (root/'status.json').write_text('{"phase":"download"}')
            self.assertEqual(retention.clean_staging(root)['skipped'],'updater is not idle after success')

    @unittest.skipUnless(os.name=='posix','Creates a real symlink')
    def test_staging_rejects_links_and_preserves_unknown_directory(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp).resolve();folder=root/'staging';folder.mkdir();(root/'status.json').write_text('{"phase":"succeeded"}')
            for i in range(1,4):
                p=folder/f'2026120{i}T000000Z-abcdef';p.mkdir();(p/'release.json').write_text('{"version":"0.20.39"}')
                if i==1:(p/'outside').symlink_to(root/'status.json')
            self.assertEqual(retention.clean_staging(root,'0.20.39')['removed'],0)
            self.assertTrue((folder/'20261201T000000Z-abcdef').exists())

if __name__=='__main__':unittest.main()
