#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: settings
short_description: Manage IANN's global settings
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Sets one of IANN's global sections (defaults, SSH, email server, sign-in, ...) through its configuration API.
  - A section that your own configuration files already set can't be set through the API as well (the task fails
    and says where it is set); remove it from your files to manage it with Ansible.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  section:
    description:
      - V(server) is IANN's C(server) block, except C(listen), C(data_dir), C(tls_cert_file) and C(tls_key_file), which IANN reads
        at start-up and which must be in your configuration file.
      - V(auth) holds C(password_reset) and C(oidc) (single sign-on); V(defaults) the check defaults; V(ssh) the global SSH settings;
        V(docker), V(kubectl) and V(winrm) the defaults of those connection types;
        V(smtp) the email server (C(notifications.smtp)); V(notifications) holds C(default_rollup) and C(default_renotify).
    type: str
    required: true
    choices: [server, auth, defaults, ssh, docker, kubectl, winrm, smtp, notifications]
  settings:
    description:
      - The section's fields, as in IANN's YAML. Fields left out are removed (IANN's default applies).
      - Secrets read back show as C(********); sending that value keeps the stored secret.
    type: dict
    default: {}
  state:
    description:
      - V(present) makes the section exactly O(settings); V(absent) removes it from IANN's file.
    type: str
    default: present
    choices: [present, absent]
"""

EXAMPLES = r"""
- name: Check defaults
  iann.iann.settings:
    section: defaults
    settings:
      interval: 1m
      retry_interval: 15s
      max_attempts: 3
      environment: prod

- name: Email server
  iann.iann.settings:
    section: smtp
    settings:
      host: smtp.example.com
      port: 587
      user: iann
      password_env: IANN_SMTP_PASSWORD
      from: iann@example.com
"""

RETURN = r"""
object:
  description: The section as IANN stored it, secrets replaced by C(********).
  returned: always
  type: dict
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import IANN, IANNError, clean, fail, finish, new_module

SECTIONS = ["server", "auth", "defaults", "ssh", "docker", "kubectl", "winrm", "smtp", "notifications"]


def main():
    module = new_module(dict(
        section=dict(type="str", required=True, choices=SECTIONS),
        settings=dict(type="dict", default={}),
        state=dict(type="str", default="present", choices=["present", "absent"]),
    ), supports_check_mode=True)
    p = module.params
    api = IANN(module)
    path = "/api/v1/config/settings/" + p["section"]
    query = {"dry_run": 1} if module.check_mode else None
    try:
        if p["state"] == "absent":
            resp = api.request("DELETE", path, query=query)
        else:
            resp = api.request("PUT", path, body=clean(p["settings"]), query=query)
    except IANNError as e:
        fail(module, e, section=p["section"])
    finish(module, resp, "settings/" + p["section"], section=p["section"])


if __name__ == "__main__":
    main()
