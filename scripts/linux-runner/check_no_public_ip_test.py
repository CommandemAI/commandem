"""Tests for check_no_public_ip.py. Run: python3 -I scripts/linux-runner/check_no_public_ip_test.py"""
import copy
import json
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import check_no_public_ip as chk  # noqa: E402


def template():
    with open(os.path.join(HERE, "run-instances.template.json")) as f:
        return json.load(f)


class LaunchTemplate(unittest.TestCase):
    def test_shipped_template_has_no_public_ipv4(self):
        self.assertEqual(chk.violations(template()), [])


class Discrimination(unittest.TestCase):
    """The checker must be able to fail: each mutation below must be refused."""

    def good(self):
        return {
            "NetworkInterfaces": [{
                "DeviceIndex": 0, "SubnetId": "s", "Groups": ["g"],
                "AssociatePublicIpAddress": False, "Ipv6AddressCount": 1,
            }],
            "MetadataOptions": {"HttpTokens": "required"},
        }

    def test_good_shape_passes(self):
        self.assertEqual(chk.violations(self.good()), [])

    def test_legacy_top_level_subnet_is_refused(self):
        legacy = {"SubnetId": "s", "SecurityGroupIds": ["g"],
                  "MetadataOptions": {"HttpTokens": "required"}}
        self.assertTrue(any("NetworkInterfaces" in v for v in chk.violations(legacy)))

    def test_public_ip_true_is_refused(self):
        p = self.good(); p["NetworkInterfaces"][0]["AssociatePublicIpAddress"] = True
        self.assertTrue(chk.violations(p))

    def test_missing_flag_is_refused(self):
        p = self.good(); del p["NetworkInterfaces"][0]["AssociatePublicIpAddress"]
        self.assertTrue(chk.violations(p))

    def test_second_interface_with_public_ip_is_refused(self):
        p = self.good()
        nic = copy.deepcopy(p["NetworkInterfaces"][0]); nic["DeviceIndex"] = 1
        nic["AssociatePublicIpAddress"] = True
        p["NetworkInterfaces"].append(nic)
        self.assertTrue(any("[1]" in v for v in chk.violations(p)))

    def test_no_ipv6_is_refused(self):
        p = self.good(); del p["NetworkInterfaces"][0]["Ipv6AddressCount"]
        self.assertTrue(any("IPv6" in v for v in chk.violations(p)))

    def test_imds_v1_is_refused(self):
        p = self.good(); p["MetadataOptions"]["HttpTokens"] = "optional"
        self.assertTrue(chk.violations(p))


class _Result(unittest.TextTestResult):
    # The stock traceback formatter crashed on this Mac's Python 3.14 (linecache
    # TypeError), hiding the failing assertion; report the exception text only.
    def _exc_info_to_string(self, err, test):
        return f"{err[0].__name__}: {err[1]}\n"


if __name__ == "__main__":
    suite = unittest.defaultTestLoader.loadTestsFromModule(sys.modules[__name__])
    res = unittest.TextTestRunner(resultclass=_Result, verbosity=2).run(suite)
    sys.exit(0 if res.wasSuccessful() else 1)
