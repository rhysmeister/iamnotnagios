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
module: environment
short_description: Manage IANN environments
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN environment O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the environment, so IANN's defaults apply; the task describes the whole environment.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The environment's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the environment; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  description:
    description:
      - "Shown in the UI"
    type: str
  color:
    description:
      - "CSS colour of the environment's tag, e.g. #d9534f"
      - "IANN's default: a theme colour."
    type: str
"""

EXAMPLES = r"""
- name: Production environment
  iann.iann.environment:
    name: prod
    description: Production
    color: "#d9534f"
"""

RETURN = r"""
object:
  description: The environment as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the environment was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    description=dict(type="str"),
    color=dict(type="str"),
)


def main():
    run_object_module("environments", FIELDS)


if __name__ == "__main__":
    main()
