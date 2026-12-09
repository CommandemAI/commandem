#!/usr/bin/env python3
"""Fail when an EC2 run-instances parameter file would give the runner a
public IPv4 address, or leaves that to the subnet's default.

Usage: python3 -I check_no_public_ip.py <params.json> [...]

Why: Mission m-b804d195 wants "no public address", not only "no inbound
rule". A top-level SubnetId (or no AssociatePublicIpAddress at all) lets the
subnet setting MapPublicIpOnLaunch decide, and the default VPC's subnets set
it to true. Only an explicit AssociatePublicIpAddress=false on every network
interface is accepted, because the file alone cannot know the subnet.

Exit 0 clean, 1 violations (printed to stderr), 2 unreadable input.
"""
import json
import sys


def violations(params):
    out = []
    ifaces = params.get("NetworkInterfaces")
    if not ifaces:
        out.append(
            "no NetworkInterfaces block: the subnet default decides the public "
            "IPv4 (use NetworkInterfaces with AssociatePublicIpAddress=false)"
        )
        ifaces = []
    for top in ("SubnetId", "SecurityGroupIds", "SecurityGroups", "AssociatePublicIpAddress"):
        if top in params and ifaces:
            out.append(f"top-level {top} conflicts with NetworkInterfaces (move it into the interface)")
    for i, nic in enumerate(ifaces):
        flag = nic.get("AssociatePublicIpAddress")
        if flag is not False:
            out.append(f"NetworkInterfaces[{i}].AssociatePublicIpAddress must be explicitly false (got {flag!r})")
        if not nic.get("SubnetId"):
            out.append(f"NetworkInterfaces[{i}] has no SubnetId")
        if not nic.get("Groups"):
            out.append(f"NetworkInterfaces[{i}] has no Groups (security group)")
        if i == 0:
            if nic.get("DeviceIndex") != 0:
                out.append("NetworkInterfaces[0].DeviceIndex must be 0")
            if not (nic.get("Ipv6AddressCount", 0) >= 1 or nic.get("Ipv6Addresses")):
                out.append(
                    "NetworkInterfaces[0] has no IPv6 address: without a public IPv4 the only "
                    "egress is IPv6 (egress-only gateway) unless a NAT or VPC endpoints exist"
                )
    if (params.get("MetadataOptions") or {}).get("HttpTokens") != "required":
        out.append("MetadataOptions.HttpTokens must be 'required' (IMDSv2)")
    return out


def main(argv):
    if len(argv) < 2:
        print("usage: check_no_public_ip.py <params.json> [...]", file=sys.stderr)
        return 2
    bad = 0
    for path in argv[1:]:
        try:
            with open(path) as f:
                params = json.load(f)
        except (OSError, ValueError) as e:
            print(f"commandem: {path}: {e}", file=sys.stderr)
            return 2
        for v in violations(params):
            print(f"{path}: {v}", file=sys.stderr)
            bad += 1
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
