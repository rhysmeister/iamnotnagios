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
module: command
short_description: Manage IANN commands (plugins and scripts)
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN command O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the command, so IANN's defaults apply; the task describes the whole command.
  - In IANN's YAML this is the C(commands.NAME) entry.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The command's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the command; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  line:
    description:
      - "Command: shell line with macros"
    type: str
  builtin:
    description:
      - "Command: one of the built-ins"
    type: str
  run_on:
    description:
      - "auto | local | remote"
      - "IANN's default: auto."
    type: str
  timeout:
    description:
      - "Check: reusable settings"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  description:
    description:
      - "Check: reusable settings"
    type: str
"""

EXAMPLES = r"""
- name: A Nagios plugin as a command
  iann.iann.command:
    name: check-ntp
    line: /usr/lib/nagios/plugins/check_ntp_time -H $HOSTADDRESS$ -w 0.5 -c 1
    run_on: local
"""

RETURN = r"""
object:
  description: The command as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the command was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    line=dict(type="str"),
    builtin=dict(type="str"),
    run_on=dict(type="str"),
    timeout=dict(type="str"),
    description=dict(type="str"),
)


def main():
    run_object_module("commands", FIELDS)


if __name__ == "__main__":
    main()
