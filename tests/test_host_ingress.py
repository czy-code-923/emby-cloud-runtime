import importlib.util
import json
from pathlib import Path
import unittest
from unittest.mock import patch
from types import SimpleNamespace

spec=importlib.util.spec_from_file_location('host_ingress',Path(__file__).parents[1]/'scripts/harden-host.py')
h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)


class HostIngressTests(unittest.TestCase):
    def test_only_owned_bridges_receive_wan_new_connection_guard(self):
        rows=[{'Driver':'bridge','Labels':{'com.docker.compose.project':project},'IPAM':{'Config':[{'Subnet':subnet}]}}
              for project,subnet in [('emby-cloud','172.18.0.0/16'),('jianwei-media','172.19.0.0/16'),('unrelated','172.20.0.0/16')]]
        calls=[]
        def run(args,**kwargs):
            calls.append((args,kwargs))
            if args[:3]==['docker','network','ls']:return 'id1 id2 id3'
            if args[:3]==['docker','network','inspect']:return json.dumps(rows)
            if args[0]=='ip':return json.dumps([{'dev':'eth0'}])
            return ''
        with patch.object(h,'run',side_effect=run),patch.object(h.subprocess,'run',return_value=SimpleNamespace(returncode=0)):
            result=h.ingress()
        rules=next(kw['input'] for args,kw in calls if args[0]=='iptables-restore')
        self.assertIn('--ctstate ESTABLISHED,RELATED -j RETURN',rules)
        self.assertIn('-i eth0 -d 172.18.0.0/16 -m conntrack --ctstate NEW -j DROP',rules)
        self.assertIn('-i eth0 -d 172.19.0.0/16',rules)
        self.assertNotIn('172.20.0.0',rules)
        self.assertNotIn('INPUT',rules)
        self.assertNotIn('OUTPUT',rules)
        self.assertEqual(result[0]['owned_subnets'],2)

    def test_no_owned_network_means_no_firewall_mutation(self):
        with patch.object(h,'run',return_value='') as call:
            self.assertEqual(h.ingress(),[])
        self.assertEqual(call.call_count,1)

    def test_bad_interface_prevents_firewall_write(self):
        rows=[{'Driver':'bridge','Labels':{'com.docker.compose.project':'emby-cloud'},'IPAM':{'Config':[{'Subnet':'172.18.0.0/16'}]}}]
        def run(args,**kwargs):
            if args[:3]==['docker','network','ls']:return 'id1'
            if args[:3]==['docker','network','inspect']:return json.dumps(rows)
            if args[0]=='ip':return json.dumps([{'dev':'eth0;other'}])
            self.fail('Unsafe firewall write')
        with patch.object(h,'run',side_effect=run),self.assertRaises(ValueError):h.ingress()
