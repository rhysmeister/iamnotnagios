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
module: check
short_description: Manage IANN named checks
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN check O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the check, so IANN's defaults apply; the task describes the whole check.
  - In IANN's YAML this is the C(checks.NAME) entry.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The check's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the check; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  command:
    description:
      - "Check: command to use"
    type: str
  args:
    description:
      - "Check: reusable settings"
      - "A mapping (C(port: 443)), a list, or a single string, as in IANN's YAML."
    type: raw
  interval:
    description:
      - "Check: reusable settings"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  retry_interval:
    description:
      - "Check: reusable settings"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  max_attempts:
    description:
      - "Check: reusable settings"
    type: int
  timeout:
    description:
      - "Check: reusable settings"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  run_on:
    description:
      - "auto | local | remote"
      - "IANN's default: auto."
    type: str
  description:
    description:
      - "Check: reusable settings"
    type: str
  flap_detection:
    description:
      - "Check: reusable settings"
    type: bool
"""

EXAMPLES = r"""
- name: Stricter disk thresholds for every linux host
  iann.iann.check:
    name: linux-disk
    command: disk
    args:
      path: all
      warn: 85
      crit: 95
"""

RETURN = r"""
object:
  description: The check as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the check was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    command=dict(type="str"),
    args=dict(type="raw"),
    interval=dict(type="str"),
    retry_interval=dict(type="str"),
    max_attempts=dict(type="int"),
    timeout=dict(type="str"),
    run_on=dict(type="str"),
    description=dict(type="str"),
    flap_detection=dict(type="bool"),
)


def main():
    run_object_module("checks", FIELDS)


if __name__ == "__main__":
    main()
