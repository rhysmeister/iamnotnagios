#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: config_object
short_description: Manage any kind of IANN configuration object
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Sets an object of any kind to exactly O(definition), or deletes it, through IANN's configuration API.
  - The per-kind modules (M(iann.iann.host), M(iann.iann.service), ...) document every field; this module takes the
    same fields as a dictionary, for example when looping over data.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  kind:
    description:
      - The kind of object, as in IANN's YAML.
    type: str
    required: true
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
      - The object's name.
    type: str
    required: true
  definition:
    description:
      - The object's fields, as in IANN's YAML (without C(name)). Fields left out are removed from the object.
      - Secret fields read back from IANN show as C(********); sending that value keeps the stored secret.
    type: dict
    default: {}
  state:
    description:
      - V(present) makes the object exactly O(definition); V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
"""

EXAMPLES = r"""
- name: Hosts from inventory data
  iann.iann.config_object:
    kind: hosts
    name: "{{ item.name }}"
    definition: "{{ item.definition }}"
  loop: "{{ iann_hosts }}"

- name: Remove a check
  iann.iann.config_object:
    kind: checks
    name: old-check
    state: absent
"""

RETURN = r"""
object:
  description: The object as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the object was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import clean, ensure_object, new_module

KINDS = ["environments", "commands", "checks", "profiles", "hosts", "host_groups", "services",
         "service_groups", "kubernetes", "downtimes", "time_periods", "webhooks", "subscriptions"]


def main():
    module = new_module(dict(
        kind=dict(type="str", required=True, choices=KINDS),
        name=dict(type="str", required=True),
        definition=dict(type="dict", default={}),
        state=dict(type="str", default="present", choices=["present", "absent"]),
    ), supports_check_mode=True)
    p = module.params
    ensure_object(module, p["kind"], p["name"], p["state"], clean(p["definition"]))


if __name__ == "__main__":
    main()
