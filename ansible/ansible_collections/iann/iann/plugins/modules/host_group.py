#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)
#
# GENERATED from IANN's configuration types and its documentation by
# internal/objects/ansible_test.go. Do not edit: run
#   IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: host_group
short_description: Manage IANN host groups
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN host group O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the host group, so IANN's defaults apply; the task describes the whole host group.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The host group's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the host group; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  description:
    description:
      - "IANN's C(description)."
    type: str
  members:
    description:
      - "Host globs / \"service\" or \"host/service\" globs"
    type: list
    elements: str
  profiles:
    description:
      - "Host groups only: profiles applied to every member"
    type: list
    elements: str
  parents:
    description:
      - "Host groups only: parents of every member, added to the host's own"
    type: list
    elements: str
"""

EXAMPLES = r"""
- name: Web servers, now and later
  iann.iann.host_group:
    name: web
    description: Web servers
    members: ["web*"]
    profiles: [linux]
"""

RETURN = r"""
object:
  description: The host group as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the host group was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    description=dict(type="str"),
    members=dict(type="list", elements="str"),
    profiles=dict(type="list", elements="str"),
    parents=dict(type="list", elements="str"),
)


def main():
    run_object_module("host_groups", FIELDS)


if __name__ == "__main__":
    main()
