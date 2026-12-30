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
module: service_group
short_description: Manage IANN service groups
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN service group O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the service group, so IANN's defaults apply; the task describes the whole service group.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The service group's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the service group; V(absent) deletes it.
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
  extend:
    description:
      - "Service groups only: add these members to the group of this name declared in another file, instead
        of declaring it again (an error). The host wizard uses it"
      - "IANN's default: false."
    type: bool
"""

EXAMPLES = r"""
- name: Everything the website needs
  iann.iann.service_group:
    name: frontend
    members: ["web*/https", "db*/postgres"]
"""

RETURN = r"""
object:
  description: The service group as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the service group was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    description=dict(type="str"),
    members=dict(type="list", elements="str"),
    extend=dict(type="bool"),
)


def main():
    run_object_module("service_groups", FIELDS)


if __name__ == "__main__":
    main()
