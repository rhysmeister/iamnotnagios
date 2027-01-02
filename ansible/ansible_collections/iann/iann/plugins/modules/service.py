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
module: service
short_description: Manage IANN services
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN service O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the service, so IANN's defaults apply; the task describes the whole service.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The service's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the service; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  description:
    description:
      - "Custom macros, and text shown in the UI; notes_url becomes a Runbook button"
    type: str
  hosts:
    description:
      - "Where it runs (globs allowed). Neither = a hostless check, run on the IANN server (see Hostless
        checks)"
    type: list
    elements: str
  host_groups:
    description:
      - "Where it runs (globs allowed). Neither = a hostless check, run on the IANN server (see Hostless
        checks)"
    type: list
    elements: str
  environment:
    description:
      - "Hostless checks only (services on a host take the host's)"
    type: str
  check:
    description:
      - "Reference a check, or a command directly"
    type: str
  command:
    description:
      - "Reference a check, or a command directly"
    type: str
  args:
    description:
      - "Merged over the check's args"
      - "A mapping (C(port: 443)), a list, or a single string, as in IANN's YAML."
    type: raw
  interval:
    description:
      - "Override the check/defaults"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  retry_interval:
    description:
      - "Override the check/defaults"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  max_attempts:
    description:
      - "Override the check/defaults"
    type: int
  timeout:
    description:
      - "Override the check/defaults"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  run_on:
    description:
      - "Override the check/defaults"
    type: str
  groups:
    description:
      - "Service groups"
    type: list
    elements: str
  depends_on:
    description:
      - "\"service\" on the same host, \"host/service\" or a host: while one fails, this service does not
        alert. See Dependencies"
    type: list
    elements: str
  flap_detection:
    description:
      - "Override the check/defaults"
    type: bool
  vars:
    description:
      - "Custom macros, and text shown in the UI; notes_url becomes a Runbook button"
    type: dict
  notes:
    description:
      - "Custom macros, and text shown in the UI; notes_url becomes a Runbook button"
    type: str
  notes_url:
    description:
      - "Custom macros, and text shown in the UI; notes_url becomes a Runbook button"
    type: str
  passive:
    description:
      - "IANN runs nothing; results are submitted (see Passive checks). No check, command, args or run_on"
      - "IANN's default: false."
    type: bool
  freshness:
    description:
      - "Passive only: no result for this long makes it CRITICAL (stale)"
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
"""

EXAMPLES = r"""
- name: HTTPS on every web server
  iann.iann.service:
    name: https
    host_groups: [web]
    command: http
    args:
      url: https://$HOSTADDRESS$/
      expect_status: 200-399
    interval: 30s
    groups: [frontend]
"""

RETURN = r"""
object:
  description: The service as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the service was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    description=dict(type="str"),
    hosts=dict(type="list", elements="str"),
    host_groups=dict(type="list", elements="str"),
    environment=dict(type="str"),
    check=dict(type="str"),
    command=dict(type="str"),
    args=dict(type="raw"),
    interval=dict(type="str"),
    retry_interval=dict(type="str"),
    max_attempts=dict(type="int"),
    timeout=dict(type="str"),
    run_on=dict(type="str"),
    groups=dict(type="list", elements="str"),
    depends_on=dict(type="list", elements="str"),
    flap_detection=dict(type="bool"),
    vars=dict(type="dict"),
    notes=dict(type="str"),
    notes_url=dict(type="str"),
    passive=dict(type="bool"),
    freshness=dict(type="str"),
)


def main():
    run_object_module("services", FIELDS)


if __name__ == "__main__":
    main()
