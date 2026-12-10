import importlib.util,os,tempfile,unittest
from pathlib import Path
spec=importlib.util.spec_from_file_location('config_permissions',Path(__file__).parents[1]/'scripts/config-permissions.py');module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)

class ConfigurationOwnership(unittest.TestCase):
 @unittest.skipUnless(os.name=='posix','requires ownership and Unix modes')
 def test_repair_private_config_before_restart_preserves_bytes(self):
  with tempfile.TemporaryDirectory() as value:
   root=Path(value);folder=root/'runtime/twilight';folder.mkdir(parents=True);p=folder/'config.toml';p.write_text('[API]\nport=5000\n');p.chmod(0o644)
   before=p.read_bytes()
   with self.assertRaises(ValueError):module.ensure(root,False,os.getuid(),os.getgid())
   self.assertTrue(module.ensure(root,True,os.getuid(),os.getgid())['corrected'])
   self.assertEqual(p.read_bytes(),before);self.assertEqual(p.stat().st_mode&0o777,0o600)
   self.assertFalse(module.ensure(root,False,os.getuid(),os.getgid())['corrected'])
 @unittest.skipUnless(os.name=='posix','requires symlinks')
 def test_repair_rejects_symlink_without_modifying_target(self):
  with tempfile.TemporaryDirectory() as value:
   root=Path(value);folder=root/'runtime/twilight';folder.mkdir(parents=True);outside=root/'outside';outside.write_text('private');(folder/'config.toml').symlink_to(outside)
   with self.assertRaises(ValueError):module.ensure(root,True)
   self.assertEqual(outside.read_text(),'private')
