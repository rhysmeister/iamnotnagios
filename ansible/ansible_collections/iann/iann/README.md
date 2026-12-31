# iann.iann – configure IANN with Ansible

Modules for [IANN](../../../../README.md) (I Am Not Nagios), driving its configuration API
(`/api/v1/config`) and users API (`/api/users`). Every kind of configuration object has a
module, and global settings and users have one too:

| Module | Manages |
|---|---|
| `iann.iann.host` | hosts |
| `iann.iann.host_group` | host groups |
| `iann.iann.service` | services |
| `iann.iann.service_group` | service groups |
| `iann.iann.environment` | environments |
| `iann.iann.check` | named checks (e.g. thresholds for every host) |
| `iann.iann.command` | commands (Nagios plugins, scripts) |
| `iann.iann.profile` | host profiles |
| `iann.iann.kubernetes_cluster` | Kubernetes clusters |
| `iann.iann.downtime` | downtimes (maintenance windows), e.g. around a patching playbook |
| `iann.iann.time_period` | time periods (business hours, holidays) for subscriptions |
| `iann.iann.webhook` | webhooks (Slack, Teams, PagerDuty…) |
| `iann.iann.subscription` | alert subscriptions |
| `iann.iann.settings` | global sections: defaults, ssh, smtp, auth, server, notifications |
| `iann.iann.config_object` | any kind, with the fields as a dictionary |
| `iann.iann.config_info` | read objects, settings or the schema |
| `iann.iann.user` | user accounts: role, environments, disabled, password |

All modules support check mode (IANN validates the change without saving) and diff mode,
and are idempotent: IANN itself says whether a change changed anything.

## How it works

- Changes go to IANN's own file `data/objects.yaml`. Your hand-written YAML is never
  changed; objects defined there can be read (`config_info`) but not changed by Ansible.
  For an IANN run entirely by Ansible, keep `iann.yaml` to the `server:` block.
- Each task describes a **whole** object: options left out are removed (IANN's defaults apply).
- Every change is checked against the whole configuration first. A change that would make it
  invalid fails with IANN's problems and hints, and nothing is saved.
- `iann.iann.user` works on accounts (`data/users.json`), not configuration: options left out
  keep their current value, and `password` is set only when the user is created unless
  `update_password: always`.
- Secrets (webhook URLs and headers, the SMTP password, the OIDC client secret) are never
  returned; prefer the `*_env` options, which name environment variables on the IANN server.

## Setup

1. Create an API token for an admin user: on the IANN profile page (**API tokens**), or
   `iann token create alice -name ansible -expires 90d`. To limit it, add
   `-scopes config:write` (every module but `user`), plus `actions:write` for `downtime`, or
   `admin` for `user`.
2. Install the collection: `ansible-galaxy collection install /path/to/iann/ansible/ansible_collections/iann/iann`
   (or build it with `ansible-galaxy collection build` there).
3. Set `IANN_URL` and `IANN_TOKEN`, or the `iann_url` and `iann_token` options, for example
   once for every module with `module_defaults`:

```yaml
- hosts: localhost
  connection: local
  gather_facts: false
  module_defaults:
    group/iann.iann.iann:
      iann_url: https://iann.example.com
      iann_token: "{{ vault_iann_token }}"
  tasks:
    - name: Web servers
      iann.iann.host_group:
        name: web
        members: ["web*"]
        profiles: [linux]

    - name: Hosts
      iann.iann.host:
        name: "{{ item }}"
        address: "{{ hostvars[item].ansible_host }}"
        environment: prod
        ssh: { user: iann }
      loop: "{{ groups['webservers'] }}"

    - name: HTTPS on every web server
      iann.iann.service:
        name: https
        host_groups: [web]
        command: http
        args: { url: "https://$HOSTADDRESS$/", expect_status: 200-399 }
```

See `ansible-doc iann.iann.host` (and the others) for every option, and IANN's
**Documentation → Configuration API & Ansible**.

## Development

The per-kind modules are generated from IANN's configuration types and the configuration
reference in its documentation: don't edit them, run
`IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible` in the IANN repository.
`test/ansible/run.sh` there runs a playbook against a real IANN.
