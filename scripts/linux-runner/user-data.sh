#cloud-boothook
#!/bin/bash
# commandem-build-runner has no public IPv4. SSM reaches AWS over IPv6 dual-stack
# endpoints, which the agent only uses when UseDualStackEndpoint is true.
mkdir -p /etc/amazon/ssm
if ! grep -q UseDualStackEndpoint /etc/amazon/ssm/amazon-ssm-agent.json 2>/dev/null; then
  printf '{\n  "Agent": {\n    "Region": "us-east-1",\n    "UseDualStackEndpoint": true\n  }\n}\n' > /etc/amazon/ssm/amazon-ssm-agent.json
fi
exit 0
