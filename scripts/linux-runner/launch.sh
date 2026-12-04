#!/bin/bash
# Build the run-instances parameters for the Linux build runner. Default is a
# print of the parameters (no AWS write; only describe/get calls). --execute
# launches it, which costs money and needs the owner's approval first.
#
# Network shape (Mission m-b804d195): no public IPv4 on any interface; the
# runner sits in a subnet tagged project=commandem purpose=build-runner that has
# no IPv4 internet route and an IPv6 egress-only gateway; access is SSM only.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
region=${AWS_REGION:-us-east-1}
execute=0; spot=0
for a in "$@"; do
  case $a in
    --execute) execute=1 ;;
    --spot) spot=1 ;;
    *) echo "commandem: unknown flag $a" >&2; exit 2 ;;
  esac
done

# Resolve ids by tag at run time so no account ids live in the repo.
q() { aws "$@" --region "$region" --output text; }
subnet=$(q ec2 describe-subnets --filters Name=tag:purpose,Values=build-runner Name=tag:project,Values=commandem --query 'Subnets[0].SubnetId')
sg=$(q ec2 describe-security-groups --filters Name=tag:purpose,Values=build-runner Name=tag:project,Values=commandem --query 'SecurityGroups[0].GroupId')
ami=$(q ssm get-parameter --name /aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64 --query Parameter.Value)
for v in subnet sg ami; do
  if [ -z "${!v}" ] || [ "${!v}" = None ]; then
    echo "commandem: could not resolve $v (tag the runner network project=commandem purpose=build-runner)" >&2
    exit 1
  fi
done

d=$(mktemp -d /tmp/linux-runner-launch.XXXXXX)
trap 'rm -rf "$d"' EXIT
python3 -I - "$here" "$d/params.json" "$subnet" "$sg" "$ami" "$spot" <<'PY'
import json, sys
here, dst, subnet, sg, ami, spot = sys.argv[1:]
text = open(here + "/run-instances.template.json").read()
for k, v in (("{{SUBNET_ID}}", subnet), ("{{SECURITY_GROUP_ID}}", sg), ("{{AMI_ID}}", ami)):
    text = text.replace(k, v)
p = json.loads(text)
p["UserData"] = open(here + "/user-data.sh").read()
if spot == "1":
    p["InstanceMarketOptions"] = {"MarketType": "spot", "SpotOptions": {"SpotInstanceType": "one-time", "InstanceInterruptionBehavior": "terminate"}}
json.dump(p, open(dst, "w"), indent=2)
PY
# Refuse to launch anything the checker rejects.
python3 -I "$here/check_no_public_ip.py" "$d/params.json"
if [ "$execute" = 0 ]; then
  cat "$d/params.json"
  echo "commandem: print only; --execute launches it (costs money, needs owner approval)" >&2
  exit 0
fi
aws ec2 run-instances --region "$region" --cli-input-json "file://$d/params.json" --query 'Instances[0].InstanceId' --output text
