#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: config_info
short_description: Read IANN's configuration
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Reads objects, settings or the configuration schema from IANN's configuration API.
  - Objects from your own YAML files are included (with C(managed=false) and where they are defined), as are those
    Ansible or the web UI manage (C(managed=true)).
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  kind:
    description:
      - The kind of object to list. Leave out for a summary of every kind and section.
    type: str
    choices:
      - environments
      - commands
      - checks
      - profiles
      - hosts
      - host_groups
      - services
      - service_groups
      - kubernetes
      - downtimes
      - time_periods
      - webhooks
      - subscriptions
  name:
    description:
      - One object of O(kind) to read.
    type: str
  section:
    description:
      - A settings section to read, with the values IANN runs with (C(effective)).
    type: str
    choices: [server, auth, defaults, ssh, docker, kubectl, winrm, smtp, notifications]
  schema:
    description:
      - Return the configuration schema (every kind, section and field) instead.
    type: bool
    default: false
"""

EXAMPLES = r"""
- name: All hosts
  iann.iann.config_info:
    kind: hosts
  register: found_hosts

- name: Hosts defined in your own files
  ansible.builtin.debug:
    msg: "{{ found_hosts.objects | rejectattr('managed') | map(attribute='name') | list }}"

- name: Effective check defaults
  iann.iann.config_info:
    section: defaults
  register: defaults
"""

RETURN = r"""
objects:
  description: The objects of O(kind), each with C(name), C(managed), C(src) and C(object).
  returned: when kind is given without name
  type: list
  elements: dict
object:
  description: The object or section.
  returned: when name or section is given
  type: dict
config:
  description: The API's answer (summary, schema, one object with C(elsewhere), or a section with C(effective)).
  returned: always
  type: dict
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import IANN, IANNError, fail, new_module
from ansible.module_utils.six.moves.urllib.parse import quote

KINDS = ["environments", "commands", "checks", "profiles", "hosts", "host_groups", "services",
         "service_groups", "kubernetes", "downtimes", "time_periods", "webhooks", "subscriptions"]
SECTIONS = ["server", "auth", "defaults", "ssh", "docker", "kubectl", "winrm", "smtp", "notifications"]


def main():
    module = new_module(dict(
        kind=dict(type="str", choices=KINDS),
        name=dict(type="str"),
        section=dict(type="str", choices=SECTIONS),
        schema=dict(type="bool", default=False),
    ), supports_check_mode=True, mutually_exclusive=[["kind", "section", "schema"]], required_by={"name": "kind"})
    p = module.params
    if p["schema"]:
        path = "/api/v1/config/schema"
    elif p["section"]:
        path = "/api/v1/config/settings/" + p["section"]
    elif p["kind"] and p["name"]:
        path = "/api/v1/config/%s/%s" % (p["kind"], quote(p["name"], safe=""))
    elif p["kind"]:
        path = "/api/v1/config/" + p["kind"]
    else:
        path = "/api/v1/config"
    try:
        resp = IANN(module).request("GET", path)
    except IANNError as e:
        fail(module, e)
    result = dict(changed=False, config=resp)
    if "items" in resp:
        result["objects"] = resp["items"]
    if "object" in resp:
        result["object"] = resp["object"]
    module.exit_json(**result)


if __name__ == "__main__":
    main()
