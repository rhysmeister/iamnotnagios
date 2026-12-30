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
module: profile
short_description: Manage IANN host profiles
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN profile O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the profile, so IANN's defaults apply; the task describes the whole profile.
  - In IANN's YAML this is the C(profiles.NAME) entry.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The profile's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the profile; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  description:
    description:
      - "IANN's C(description)."
    type: str
  include:
    description:
      - "Profiles to start from"
    type: list
    elements: str
  exclude:
    description:
      - "Service names to drop (globs)"
    type: list
    elements: str
  services:
    description:
      - "Like services[], without hosts, host_groups or environment"
    type: list
    elements: dict
"""

EXAMPLES = r"""
- name: Web server profile
  iann.iann.profile:
    name: web
    include: [linux]
    services:
      - name: nginx
        command: procs
        args: { name: nginx }
"""

RETURN = r"""
object:
  description: The profile as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the profile was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    description=dict(type="str"),
    include=dict(type="list", elements="str"),
    exclude=dict(type="list", elements="str"),
    services=dict(type="list", elements="dict"),
)


def main():
    run_object_module("profiles", FIELDS)


if __name__ == "__main__":
    main()
