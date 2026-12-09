import hashlib,importlib.util,tempfile,unittest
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

    def test_two_recovery_points_override_small_capacity_budget(self):
        files=[{'name':f'full-2026120{i}T000000Z.tar.gz.age','size':10} for i in range(1,5)]
        removed=retention.select(files,3,1)
        self.assertEqual({x['name'] for x in removed},{files[0]['name'],files[1]['name']})

if __name__=='__main__':unittest.main()
