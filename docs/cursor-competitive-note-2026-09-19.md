# Cursor ownership, remote-agent pricing, and the Commandem comparison

Checked: 2026-09-19

## Verified facts

Cursor announced that it has officially been acquired by SpaceX:

- https://cursor.com/blog/joining-spacex

Cursor has a free Hobby tier, but it includes only limited Agent requests and
does not list Cloud Agents. Cloud Agents require a paid plan. Current individual
plans are Pro at $20/month, Pro Plus at $60/month, and Ultra at $200/month.
Teams costs $40/user/month for Standard or $120/user/month for Premium.

- https://cursor.com/pricing
- https://cursor.com/docs/models-and-pricing

Cloud Agent work is charged at the selected model's API price. Paid plans carry
included usage pools; after the pool is consumed, on-demand usage continues at
the same rates. Cursor's own guidance says daily Agent users typically consume
$60-$100/month in total usage and power users running multiple agents or
automations often consume $200+/month.

- https://cursor.com/docs/cloud-agent
- https://cursor.com/docs/models-and-pricing

Cursor's managed service is substantial: it provisions isolated cloud VMs,
manages their lifecycle and snapshots, captures artifacts, and exposes secrets
and network controls. It can start agents from web, iOS, Slack, source-control
comments, Linear, or API, and it supports multi-repository environments.

## Honest Commandem comparison

Commandem itself has no subscription charge. It coordinates user-owned
projects and can route work through several CLI providers, accounts, named API
profiles, and local models. Users still pay whatever their chosen model,
subscription, API, or machine costs.

The closest proven overlap today is the operator workflow: stage or dispatch
work, isolate it in a worktree, monitor it away from the editor, intervene, and
review a receipt. Commandem does this on hardware and provider accounts the user
controls, without adding a Commandem service fee.

Do not claim full hosted parity yet. Cursor supplies managed remote VMs as a
service. Commandem's Outpost and remote-node paths exist but have not completed
a real registered-node field exercise; phase 345 records them as design
readiness. A free, self-hosted remote-runner experience is therefore an
important opportunity rather than a shipped equivalence claim.

## Positioning implication

SpaceX ownership is a verifiable fact. Whether it harms Cursor's reputation is
a user judgment to measure, not a product fact. The defensible message is that
Commandem is independent and provider-neutral: users keep their projects,
execution, conversation graph, planning state, and evidence layer outside any
single model vendor's product strategy.

This creates a durable contrast:

- Cursor sells a managed, vertically integrated agent service with paid remote
  execution and usage pools.
- Commandem can become the free coordination layer over machines, agents, and
  accounts the user already controls.

The presentation should lead with freedom of choice and ownership rather than
attacking an individual owner or assuming every user shares the same view of
the acquisition.
